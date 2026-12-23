package recovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Replicate copies all verified encrypted snapshots to an existing private directory.
// An interrupted staging copy is retried on the next call. Existing snapshots are
// compared and never replaced. The recovery identity is never copied.
func Replicate(ctx context.Context, repo, destination, key string) error {
	repo, err := directoryWithoutSymlinks(repo)
	if err != nil {
		return fmt.Errorf("backup directory: %w", err)
	}
	destination, err = directoryWithoutSymlinks(destination)
	if err != nil {
		return fmt.Errorf("replica directory: %w", err)
	}
	info, err := os.Stat(destination)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return errors.New("replica directory must be private (0700)")
	}
	if err = ValidateReplicaPaths(repo, destination, key); err != nil {
		return err
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || contains(destination, tmp) {
		return errors.New("temporary directory must be outside replica")
	}
	sourceLock, err := lockDirectory(repo)
	if err != nil {
		return err
	}
	defer unlockDirectory(sourceLock)
	destLock, err := lockDirectory(destination)
	if err != nil {
		return err
	}
	defer unlockDirectory(destLock)
	names, err := List(repo)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("no snapshots to replicate")
	}
	var failures []error
	for _, name := range names {
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), errors.Join(failures...))
		}
		if err := replicateSnapshot(ctx, repo, destination, key, name); err != nil {
			failures = append(failures, fmt.Errorf("replicate snapshot %s: %w", name, err))
		}
	}
	return errors.Join(errors.Join(failures...), syncDirectory(destination))
}

func ValidateReplicaPaths(repo, destination, key string) error {
	r, err := prospectivePath(repo)
	if err != nil {
		return err
	}
	d, err := prospectivePath(destination)
	if err != nil {
		return err
	}
	k, err := prospectivePath(key)
	if err != nil {
		return err
	}
	if contains(r, d) || contains(d, r) || contains(d, k) {
		return errors.New("backup, replica and recovery key paths must not overlap")
	}
	return nil
}

func prospectivePath(path string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(p)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", err
		}
		suffix = append(suffix, filepath.Base(p))
		p = parent
	}
}

func replicateSnapshot(ctx context.Context, repo, destination, key, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	source := filepath.Join(repo, name)
	if _, err := directoryWithoutSymlinks(source); err != nil {
		return err
	}
	inventoryFile, err := regularFile(filepath.Join(source, "inventory.age"))
	if err != nil {
		return err
	}
	inventoryFile.Close()
	data, err := openPart(source, "inventory.age", key)
	if err != nil {
		return err
	}
	var m inventory
	if err = json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m.Version != 1 || m.Snapshot != name || len(m.Databases) == 0 {
		return errors.New("invalid snapshot inventory")
	}
	allowed := map[string]bool{"inventory.age": true}
	for db, hashes := range m.Databases {
		if db == "" || filepath.Base(db) != db || len(hashes) == 0 {
			return errors.New("invalid database entry")
		}
		for i := range hashes {
			allowed[part(db, i)] = true
		}
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	if len(entries) != len(allowed) {
		return errors.New("unexpected or missing source snapshot files")
	}
	for _, e := range entries {
		if !allowed[e.Name()] || !e.Type().IsRegular() {
			return errors.New("invalid source snapshot entry")
		}
	}
	if err := unpack(ctx, source, name, key, "", false); err != nil {
		return fmt.Errorf("verify source: %w", err)
	}
	target := filepath.Join(destination, name)
	if _, err := os.Lstat(target); err == nil {
		return verifyReplica(ctx, source, target, key, name, entries)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	stage := filepath.Join(destination, ".pending-replica-"+name)
	if err := os.Mkdir(stage, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(stage)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("invalid replica staging directory")
	}
	pending, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	for _, e := range pending {
		if !allowed[e.Name()] || !e.Type().IsRegular() {
			return errors.New("unexpected entry in replica staging directory")
		}
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := copyEncrypted(filepath.Join(source, e.Name()), filepath.Join(stage, e.Name())); err != nil {
			return err
		}
	}
	if err := verifyReplica(ctx, source, stage, key, name, entries); err != nil {
		return fmt.Errorf("verify staged replica: %w", err)
	}
	if err := syncDirectory(stage); err != nil {
		return err
	}
	if err := renameExclusive(stage, target); err != nil {
		if errors.Is(err, os.ErrExist) {
			return verifyReplica(ctx, source, target, key, name, entries)
		}
		return err
	}
	return syncDirectory(destination)
}

func verifyReplica(ctx context.Context, source, target, key, name string, entries []os.DirEntry) error {
	if _, err := directoryWithoutSymlinks(target); err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return errors.New("replica snapshot directory must be private")
	}
	existing, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	if len(existing) != len(entries) {
		return errors.New("replica snapshot differs; it was not overwritten")
	}
	for _, e := range entries {
		in, err := regularFile(filepath.Join(source, e.Name()))
		if err != nil {
			return err
		}
		err = compareEncrypted(in, filepath.Join(target, e.Name()))
		in.Close()
		if err != nil {
			return err
		}
	}
	return unpack(ctx, target, name, key, "", false)
}

func contains(parent, child string) bool {
	root, err := os.Stat(parent)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return true
	}
	for {
		if strings.EqualFold(parent, child) {
			return true
		}
		if root != nil {
			info, err := os.Stat(child)
			if err == nil && os.SameFile(root, info) {
				return true
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return true
			}
		}
		next := filepath.Dir(child)
		if next == child {
			return false
		}
		child = next
	}
}

func directoryWithoutSymlinks(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	volume := filepath.VolumeName(abs)
	cur := volume + string(filepath.Separator)
	for _, component := range strings.Split(strings.TrimPrefix(abs, cur), string(filepath.Separator)) {
		if component == "" {
			continue
		}
		cur = filepath.Join(cur, component)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("expected an existing directory without symbolic links")
		}
	}
	return abs, nil
}

func lockDirectory(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("cannot lock directory: %w", err)
	}
	return f, nil
}

func unlockDirectory(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }

func regularFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("expected a regular encrypted file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, errors.New("encrypted file changed while opening")
	}
	return f, nil
}

func copyEncrypted(src, dst string) error {
	in, err := regularFile(src)
	if err != nil {
		return err
	}
	defer in.Close()
	// Only resume a private staging file whose bytes match the source prefix.
	if info, err := os.Lstat(dst); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return errors.New("invalid staged file")
		}
		if err := compareEncrypted(io.LimitReader(in, info.Size()), dst); err != nil {
			return err
		}
		if srcInfo, err := in.Stat(); err == nil && srcInfo.Size() == info.Size() {
			staged, err := regularFile(dst)
			if err != nil {
				return err
			}
			defer staged.Close()
			return staged.Sync()
		}
		if err := os.Remove(dst); err != nil {
			return err
		}
		if _, err := in.Seek(0, io.SeekStart); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	return out.Close()
}

func compareEncrypted(in io.Reader, dst string) error {
	existing, err := regularFile(dst)
	if err != nil {
		return err
	}
	defer existing.Close()
	a, b := sha256.New(), sha256.New()
	if _, err = io.Copy(a, in); err != nil {
		return err
	}
	if _, err = io.Copy(b, existing); err != nil {
		return err
	}
	if string(a.Sum(nil)) != string(b.Sum(nil)) {
		return errors.New("existing replica differs; it was not overwritten")
	}
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
