package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/TheAngryPit/meetcrawl/internal/source"
	ckconfig "github.com/openclaw/crawlkit/config"
)

const (
	AppName   = "exportcrawl"
	ConfigEnv = "EXPORTCRAWL_CONFIG"
)

type Config struct {
	Version      int    `toml:"version" json:"version"`
	DBPath       string `toml:"db_path" json:"db_path"`
	CacheDir     string `toml:"cache_dir" json:"cache_dir"`
	LogDir       string `toml:"log_dir" json:"log_dir"`
	SourceDir    string `toml:"source_dir,omitempty" json:"source_dir,omitempty"`
	PrivacyClass string `toml:"privacy_class,omitempty" json:"privacy_class,omitempty"`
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
		Version:      1,
		DBPath:       paths.DBPath,
		CacheDir:     paths.CacheDir,
		LogDir:       paths.LogDir,
		PrivacyClass: string(source.PrivacyPrivate),
	}
	return cfg, paths.ConfigPath, nil
}

func (c Config) Privacy() (source.PrivacyClass, error) {
	class := source.PrivacyClass(c.PrivacyClass)
	switch class {
	case source.PrivacyPrivate, source.PrivacyRestricted, source.PrivacyShareable:
		return class, nil
	default:
		return "", fmt.Errorf("exportcrawl: unknown privacy_class %q", c.PrivacyClass)
	}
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
