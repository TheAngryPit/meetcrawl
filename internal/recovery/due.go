package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

const snapshotFormat = "mc-20060102T150405.000000000Z"

func CreateDue(ctx context.Context, c config.Config, repo, key string, interval time.Duration, maximum int) (string, bool, error) {
	if interval < 0 || maximum < 0 {
		return "", false, errors.New("invalid backup policy")
	}
	if interval == 0 {
		if err := os.MkdirAll(repo, 0700); err != nil {
			return "", false, err
		}
	}
	dir, err := os.Open(repo)
	if err != nil {
		return "", false, err
	}
	defer dir.Close()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return "", false, fmt.Errorf("cannot lock backup directory: %w", err)
	}
	defer syscall.Flock(int(dir.Fd()), syscall.LOCK_UN)
	names, err := List(repo)
	if err != nil {
		return "", false, err
	}
	if len(names) == 0 && interval > 0 {
		return "", false, errors.New("create and verify a first manual backup before scheduling")
	}
	if err := validateKeyPath(repo, key); err != nil {
		return "", false, err
	}
	required := map[string]bool{}
	if len(names) > 0 {
		latest := names[len(names)-1]
		stamp, err := time.Parse(snapshotFormat, latest)
		if err != nil || stamp.After(time.Now()) {
			return "", false, errors.New("invalid or future snapshot time")
		}
		changed, err := checkContinuity(ctx, c, repo, key, names, stamp, required)
		if err != nil {
			return "", false, err
		}
		if interval > 0 && !changed && time.Since(stamp) < interval {
			if _, err := Recover(ctx, repo, latest, key, "", false); err != nil {
				return "", false, fmt.Errorf("latest backup verification failed: %w", err)
			}
			return latest, false, nil
		}
	}
	if maximum > 0 && len(names) >= maximum {
		return "", false, errors.New("snapshot limit reached, no snapshots deleted")
	}
	id, err := createLocked(ctx, c, repo, key, names, required)
	return id, err == nil, err
}

func checkContinuity(ctx context.Context, c config.Config, repo, key string, names []string, stamp time.Time, required map[string]bool) (bool, error) {
	info, err := os.Lstat(key)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return false, errors.New("expected the existing private recovery key")
	}
	previous := map[string]bool{}
	var prior inventory
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		data, err := openPart(filepath.Join(repo, name), "inventory.age", key)
		if err != nil {
			return false, errors.New("cannot read existing snapshot inventory with this recovery key")
		}
		prior = inventory{}
		if json.Unmarshal(data, &prior) != nil || prior.Version != 1 || prior.Snapshot != name || len(prior.Databases) == 0 {
			return false, errors.New("invalid existing snapshot inventory")
		}
		for source := range prior.Databases {
			previous[source] = true
		}
	}
	changed := !reflect.DeepEqual(prior.Privacy, c.Privacy) || !reflect.DeepEqual(prior.MCP, c.MCP) || prior.ExportPrivacy != c.ExportFile.PrivacyClass
	for name, path := range paths(c) {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && !previous[name] {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return false, fmt.Errorf("missing or inaccessible backup source: %s", name)
		}
		if info.Mode().Perm()&0400 == 0 || info.Size() == 0 {
			return false, fmt.Errorf("unreadable backup source: %s", name)
		}
		db, err := database(path)
		if err != nil {
			return false, err
		}
		var schema int
		err = db.QueryRowContext(ctx, "pragma schema_version").Scan(&schema)
		db.Close()
		if err != nil {
			return false, fmt.Errorf("unreadable backup source: %s", name)
		}
		required[name] = true
		delete(previous, name)
		if prior.Databases[name] == nil || info.ModTime().After(stamp) {
			changed = true
		}
		wal, err := os.Lstat(path + "-wal")
		if err == nil {
			if !wal.Mode().IsRegular() {
				return false, errors.New("invalid database journal")
			}
			if wal.Size() > 0 && wal.ModTime().After(stamp) {
				changed = true
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	if len(previous) > 0 {
		return false, errors.New("previously backed up source is no longer configured")
	}
	return changed, nil
}
