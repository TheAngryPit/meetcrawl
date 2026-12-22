package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	ckconfig "github.com/openclaw/crawlkit/config"
)

const (
	AppName   = "gmeetcrawl"
	ConfigEnv = "GMEETCRAWL_CONFIG"
)

type Config struct {
	Version               int      `toml:"version" json:"version"`
	DBPath                string   `toml:"db_path" json:"db_path"`
	CacheDir              string   `toml:"cache_dir" json:"cache_dir"`
	LogDir                string   `toml:"log_dir" json:"log_dir"`
	IncludePDFAttachments bool     `toml:"include_pdf_attachments,omitempty" json:"include_pdf_attachments,omitempty"`
	MeetFolderRoots       []string `toml:"meet_folder_roots" json:"meet_folder_roots"`
	OAuthClientPath       string   `toml:"oauth_client_path,omitempty" json:"oauth_client_path,omitempty"`
	TokenPath             string   `toml:"token_path,omitempty" json:"token_path,omitempty"`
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
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, "", err
	}
	cfg := Config{
		Version:         1,
		DBPath:          paths.DBPath,
		CacheDir:        paths.CacheDir,
		LogDir:          paths.LogDir,
		MeetFolderRoots: []string{"Google Meet"},
		OAuthClientPath: filepath.Join(home, ".config", "gmeetcrawl", "oauth-client.json"),
		TokenPath:       filepath.Join(home, ".config", "gmeetcrawl", "token.json"),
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
