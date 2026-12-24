package granolamcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const maxProgressBytes = 64 << 20

var ErrCheckpoint = errors.New("invalid or inaccessible Granola MCP checkpoint; check permissions or move the damaged checkpoint aside in granola-mcp-progress in your user cache before retrying")

var errProgress = ErrCheckpoint

var ErrCheckpointWrite = errors.New("cannot save Granola MCP checkpoint in granola-mcp-progress in your user cache; check permissions and disk space before retrying")

var ErrBusy = errors.New("cannot lock Granola MCP progress; wait for any other sync to finish and retry")

type savedProgress struct {
	Scope  string
	Rows   map[string]Meeting
	Digest string
}

func validDigest(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func progressPath(scope string, create bool) (string, error) {
	if !validDigest(scope) {
		return "", errProgress
	}
	dir, err := progressDir(create)
	if err != nil || dir == "" {
		return "", err
	}
	return filepath.Join(dir, scope+".json"), nil
}

func progressDir(create bool) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(cache) {
		return "", errProgress
	}
	dir := filepath.Join(cache, "granola-mcp-progress")
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", errProgress
		}
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && !create {
		return "", nil
	}
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errProgress
	}
	return dir, nil
}

func lockProgress() (*os.File, error) {
	dir, err := progressDir(true)
	if err != nil {
		return nil, ErrCheckpointWrite
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, ErrCheckpointWrite
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrBusy
	}
	return f, nil
}

func progressDigest(scope string, rows map[string]Meeting) (string, error) {
	if len(rows) == 0 {
		return "", errProgress
	}
	for id, m := range rows {
		parts := strings.Split(id, ":")
		if id != m.ID || len(parts) != 3 || parts[0] != "mcp" || !validDigest(parts[1]) || !validDigest(parts[2]) {
			return "", errProgress
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", errProgress
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(scope), raw...))), nil
}

func loadWithRecovery(scope string, recovered func()) (map[string]Meeting, error) {
	empty := make(map[string]Meeting)
	path, err := progressPath(scope, false)
	if err != nil || path == "" {
		return empty, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxProgressBytes {
		return nil, errProgress
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errProgress
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errProgress
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxProgressBytes+1))
	var p savedProgress
	if err != nil || int64(len(raw)) != info.Size() || json.Unmarshal(raw, &p) != nil || p.Scope != scope {
		return nil, errProgress
	}
	digest, err := progressDigest(scope, p.Rows)
	if err != nil || digest != p.Digest {
		return nil, errProgress
	}
	canonical, err := json.Marshal(p)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, errProgress
	}
	if time.Since(info.ModTime()) > 7*24*time.Hour {
		if err := preserveStale(path, opened); err != nil {
			return nil, ErrCheckpointWrite
		}
		if recovered != nil {
			recovered()
		}
		return empty, nil
	}
	return p.Rows, nil
}

func preserveStale(path string, opened os.FileInfo) error {
	dst, err := os.CreateTemp(filepath.Dir(path), "stale-*.json")
	if err != nil {
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(dst.Name())
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, current) || os.Rename(path, dst.Name()) != nil {
		os.Remove(dst.Name())
		return errProgress
	}
	return nil
}

func saveProgress(scope string, rows map[string]Meeting) error {
	if len(rows) == 0 {
		return clearProgress(scope)
	}
	return writeProgress(scope, rows, false)
}

func saveUnlisted(scope string, rows map[string]Meeting) error {
	return writeProgress(scope, rows, true)
}

func writeProgress(scope string, rows map[string]Meeting, unlisted bool) error {
	path, err := progressPath(scope, true)
	if err != nil {
		return err
	}
	digest, err := progressDigest(scope, rows)
	if err != nil {
		return err
	}
	if unlisted {
		path = filepath.Join(filepath.Dir(path), "unlisted-"+digest+".json")
	}
	raw, err := json.Marshal(savedProgress{scope, rows, digest})
	if err != nil || len(raw) > maxProgressBytes {
		return errProgress
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".batch-*")
	if err != nil {
		return errProgress
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errProgress
	}
	if unlisted {
		if err := os.Link(f.Name(), path); err != nil {
			info, statErr := os.Lstat(path)
			if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != int64(len(raw)) {
				return errProgress
			}
			existing, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(existing, raw) {
				return errProgress
			}
		}
		return nil
	}
	if os.Rename(f.Name(), path) != nil {
		return errProgress
	}
	return nil
}

func clearProgress(scope string) error {
	path, err := progressPath(scope, false)
	if err != nil || path == "" {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errProgress
	}
	return nil
}
