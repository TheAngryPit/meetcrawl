package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

func TestSaveKeepsConfigDirPrivate(t *testing.T) {
	t.Parallel()
	for name, existingMode := range map[string]os.FileMode{"new dir": 0, "existing 0755 dir": 0o755} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "xdg", "meetcrawl")
			if existingMode != 0 {
				if err := os.MkdirAll(dir, existingMode); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(dir, existingMode); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(dir, "config.toml")
			if err := config.Save(path, config.Config{}); err != nil {
				t.Fatalf("Save() = %v", err)
			}
			for target, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
				info, err := os.Stat(target)
				if err != nil {
					t.Fatal(err)
				}
				if got := info.Mode().Perm(); got != want {
					t.Errorf("%s mode = %o, want %o", filepath.Base(target), got, want)
				}
			}
		})
	}
}
