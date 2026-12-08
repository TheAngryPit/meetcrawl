package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	ckconfig "github.com/openclaw/crawlkit/config"
)

const (
	AppName   = "whispcrawl"
	ConfigEnv = "WHISPCRAWL_CONFIG"
)

type Config struct {
	Version  int    `toml:"version" json:"version"`
	DBPath   string `toml:"db_path" json:"db_path"`
	CacheDir string `toml:"cache_dir" json:"cache_dir"`
	LogDir   string `toml:"log_dir" json:"log_dir"`
	SourceDB string `toml:"source_db,omitempty" json:"source_db,omitempty"`
}

func App() ckconfig.App {
	return ckconfig.App{
		Name:         AppName,
		ConfigEnv:    ConfigEnv,
		PlatformDirs: runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux",
	}
}

func Defaults() (Config, string, error) {
	paths, err := App().DefaultPaths()
	if err != nil {
		return Config{}, "", err
	}
	cfg := Config{
		Version:  1,
		DBPath:   paths.DBPath,
		CacheDir: paths.CacheDir,
		LogDir:   paths.LogDir,
		SourceDB: DefaultOpenWhisprDB(),
	}
	return cfg, paths.ConfigPath, nil
}

func EnsureDirs(cfg Config) error {
	for _, dir := range []string{filepath.Dir(cfg.DBPath), cfg.CacheDir, cfg.LogDir} {
		if dir == "" || dir == "." {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}
	return nil
}

// DefaultOpenWhisprDB returns the first existing OpenWhispr database, or the
// platform's usual app-data location when none exists yet.
func DefaultOpenWhisprDB() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := openWhisprCandidates(runtime.GOOS, home, os.Getenv("XDG_CONFIG_HOME"))
	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return candidates[0]
}

// openWhisprCandidates lists likely transcriptions.db paths, native location first.
func openWhisprCandidates(goos, home, xdgConfigHome string) []string {
	var dirs []string
	if goos == "darwin" {
		dirs = append(dirs, filepath.Join(home, "Library", "Application Support"))
	}
	if filepath.IsAbs(xdgConfigHome) {
		dirs = append(dirs, xdgConfigHome)
	}
	dirs = append(dirs, filepath.Join(home, ".config"))
	var out []string
	for _, dir := range dedupe(dirs) {
		out = append(out,
			filepath.Join(dir, "OpenWhispr", "transcriptions.db"),
			filepath.Join(dir, "openwhispr", "transcriptions.db"),
		)
	}
	return out
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
