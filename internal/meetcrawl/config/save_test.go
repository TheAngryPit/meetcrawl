package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

func TestSaveKeepsOwnConfigDirPrivate(t *testing.T) {
	for name, existingMode := range map[string]os.FileMode{"new dir": 0, "existing 0755 dir": 0o755} {
		t.Run(name, func(t *testing.T) {
			xdg := filepath.Join(t.TempDir(), "xdg")
			t.Setenv("XDG_CONFIG_HOME", xdg)
			_, path, err := config.Defaults()
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Dir(path)
			if existingMode != 0 {
				mkdirMode(t, dir, existingMode)
			}
			if err := config.Save(path, config.Config{}); err != nil {
				t.Fatalf("Save() = %v", err)
			}
			assertMode(t, dir, 0o700)
			assertMode(t, path, 0o600)
		})
	}
}

func TestSaveLeavesUserChosenDirMode(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "xdg"))
	dir := filepath.Join(t.TempDir(), "shared")
	mkdirMode(t, dir, 0o755)
	path := filepath.Join(dir, "meetcrawl.toml")
	if err := config.Save(path, config.Config{}); err != nil {
		t.Fatalf("Save() = %v", err)
	}
	assertMode(t, dir, 0o755)
	assertMode(t, path, 0o600)
}

func mkdirMode(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(dir, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode = %o, want %o", filepath.Base(path), got, want)
	}
}
