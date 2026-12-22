// Package recovery saves portable, encrypted copies of meetcrawl-owned databases.
package recovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	"github.com/TheAngryPit/meetcrawl/internal/index/privacy"
	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	ck "github.com/openclaw/crawlkit/backup"
	_ "modernc.org/sqlite"
)

type inventory struct {
	Version       int
	Snapshot      string
	Privacy       privacy.Config
	MCP           config.MCPConfig
	ExportPrivacy string
	Databases     map[string][]string
}

func paths(c config.Config) map[string]string {
	p := map[string]string{"index": c.DBPath, "reads": c.ReadsDBPath}
	for _, a := range registry.IndexArchives(config.ConfigView(c), nil) {
		p[string(a.Kind)] = a.Path
	}
	return p
}

func List(repo string) ([]string, error) {
	names := []string{}
	entries, err := os.ReadDir(repo)
	if errors.Is(err, os.ErrNotExist) {
		return names, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "mc-") {
			continue
		}
		if !e.IsDir() {
			return nil, errors.New("invalid snapshot directory")
		}
		names = append(names, e.Name())
	}
	return names, nil
}

func database(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro"}
	return sql.Open("sqlite", u.String())
}

// VACUUM INTO includes committed WAL pages without copying stale free pages.
func capture(ctx context.Context, src, dst string) error {
	db, err := database(src)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", dst)
	return err
}

func check(ctx context.Context, name, path string) error {
	db, err := database(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err = db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("%s failed integrity check", name)
	}
	table := "artifacts"
	switch name {
	case "index":
		table = "meetings"
	case "reads":
		table = "read_log"
	}
	if err := db.QueryRowContext(ctx, "SELECT name FROM sqlite_schema WHERE type='table' AND name=?", table).Scan(&result); err != nil {
		return err
	}
	return checkContents(ctx, db, name)
}

const block = 4 << 20

// Hashes of ordered chunks are kept inside the encrypted inventory.
func seal(dir, name, recipient string, data []byte) error {
	encrypted, _, err := ck.EncryptShard(data, []string{recipient})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), encrypted, 0600)
}

func pack(ctx context.Context, dir, name, recipient, path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, block)
	var hashes []string
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(f, buf)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return nil, err
		}
		if err := seal(dir, part(name, len(hashes)), recipient, buf[:n]); err != nil {
			return nil, err
		}
		hashes = append(hashes, ck.SHA256Hex(buf[:n]))
	}
	return hashes, nil
}

func part(name string, i int) string { return fmt.Sprintf("%s-%06d.age", name, i) }

func Create(ctx context.Context, c config.Config, repo, key string) (string, error) {
	id, _, err := CreateDue(ctx, c, repo, key, 0, 0)
	return id, err
}

func createLocked(ctx context.Context, c config.Config, repo, key string, names []string, required map[string]bool) (string, error) {
	recipient, err := ck.RecipientFromIdentity(key)
	if len(names) == 0 && errors.Is(err, os.ErrNotExist) {
		recipient, err = ck.EnsureIdentity(key)
	}
	if err != nil {
		return "", err
	}

	dir, err := os.MkdirTemp(repo, ".pending-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	id := time.Now().UTC().Format(snapshotFormat)
	m := inventory{1, id, c.Privacy, c.MCP, c.ExportFile.PrivacyClass, map[string][]string{}}
	tmp, err := os.MkdirTemp("", "meetcrawl-capture-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for name, path := range paths(c) {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && !required[name] {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("expected regular archive: %s", name)
		}
		dst := filepath.Join(tmp, name)
		if err = capture(ctx, path, dst); err != nil {
			return "", fmt.Errorf("capture %s: %w", name, err)
		}
		m.Databases[name], err = pack(ctx, dir, name, recipient, dst)
		if err != nil {
			return "", err
		}
	}
	if len(m.Databases) == 0 || len(m.Databases) == 1 && m.Databases["reads"] != nil {
		return "", errors.New("no archives or index to back up")
	}
	data, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	if err = seal(dir, "inventory.age", recipient, data); err != nil {
		return "", err
	}
	if err = unpack(ctx, dir, id, key, "", false); err != nil {
		return "", fmt.Errorf("verification: %w", err)
	}
	return id, os.Rename(dir, filepath.Join(repo, id))
}

func Recover(ctx context.Context, repo, id, key, cfgPath string, restore bool) (string, error) {
	names, err := List(repo)
	if err != nil {
		return "", err
	}
	if id == "" && len(names) > 0 {
		id = names[len(names)-1]
	}
	if !slices.Contains(names, id) {
		return "", errors.New("snapshot not found")
	}
	return id, unpack(ctx, filepath.Join(repo, id), id, key, cfgPath, restore)
}

func openPart(dir, name, key string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	return ck.DecryptShard(b, key)
}

func unpack(ctx context.Context, dir, id, key, cfgPath string, restore bool) error {
	data, err := openPart(dir, "inventory.age", key)
	if err != nil {
		return err
	}
	var m inventory
	if err = json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m.Version != 1 || m.Snapshot != id || len(m.Databases) == 0 {
		return errors.New("invalid snapshot inventory")
	}
	if err = m.Privacy.Validate(); err != nil {
		return err
	}
	c, _, err := config.Defaults()
	if err != nil {
		return err
	}
	c.Privacy, c.MCP, c.ExportFile.PrivacyClass = m.Privacy, m.MCP, m.ExportPrivacy
	destinations := paths(c)
	tmp, err := os.MkdirTemp("", "meetcrawl-verify-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for name, hashes := range m.Databases {
		if destinations[name] == "" || len(hashes) == 0 {
			return errors.New("invalid database entry")
		}
		path := filepath.Join(tmp, name)
		if err = extract(ctx, dir, key, name, path, hashes); err != nil {
			return err
		}
		if err = check(ctx, name, path); err != nil {
			return fmt.Errorf("verify %s: %w", name, err)
		}
	}
	if _, ok := m.Databases["index"]; ok {
		if err := checkCoverage(ctx, filepath.Join(tmp, "index"), m.Databases); err != nil {
			return err
		}
	}
	if !restore {
		return nil
	}
	return install(tmp, c, cfgPath, m.Databases)
}

func extract(ctx context.Context, dir, key, name, path string, hashes []string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	for i, hash := range hashes {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := openPart(dir, part(name, i), key)
		if err != nil {
			return err
		}
		if ck.SHA256Hex(b) != hash {
			return errors.New("backup checksum mismatch")
		}
		if _, err = f.Write(b); err != nil {
			return err
		}
	}
	return f.Close()
}

// Stage each file on its destination filesystem. Link publishes without
// replacing an existing file, even when another process wins the race.
func install(tmp string, c config.Config, cfgPath string, dbs map[string][]string) error {
	targets := paths(c)
	for _, p := range targets {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if _, err := os.Lstat(p + suffix); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("restore requires empty destination: %s", p+suffix)
			}
		}
	}
	if err := config.Save(filepath.Join(tmp, "config"), c); err != nil {
		return err
	}
	var published []string
	complete := false
	defer func() {
		if !complete {
			for _, p := range published {
				os.Remove(p)
			}
		}
	}()
	names := make([]string, 0, len(dbs)+1)
	for name := range dbs {
		names = append(names, name)
	}
	targets["config"] = cfgPath
	for _, name := range append(names, "config") {
		dst := targets[name]
		if err := publish(filepath.Join(tmp, name), dst); err != nil {
			return err
		}
		published = append(published, dst)
	}
	complete = true
	return nil
}

func publish(src, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, ".restore-")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return os.Link(out.Name(), dst)
}

// An index can reference a missing archive or a temporary --*-db override.
// Reject a snapshot that would silently lose one of those sources.
func checkCoverage(ctx context.Context, index string, dbs map[string][]string) error {
	db, err := database(index)
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "select distinct source from content_sources")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if len(dbs[name]) == 0 {
			return fmt.Errorf("missing indexed archive %q: check configured paths", name)
		}
		if err := checkSourceLinks(ctx, index, name); err != nil {
			return err
		}
	}
	return rows.Err()
}

func validateKeyPath(repo, key string) error {
	if err := os.MkdirAll(filepath.Dir(key), 0700); err != nil {
		return err
	}
	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return err
	}
	keyDir, err := filepath.EvalSymlinks(filepath.Dir(key))
	if err != nil {
		return err
	}
	absRepo, err := filepath.Abs(realRepo)
	if err != nil {
		return err
	}
	absKey, err := filepath.Abs(keyDir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRepo, absKey)
	if err != nil || filepath.IsLocal(rel) {
		return errors.New("keep the recovery key outside the backup directory")
	}
	if info, err := os.Lstat(key); err == nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0) {
		return errors.New("expected a private regular recovery key (0600)")
	}
	return nil
}
