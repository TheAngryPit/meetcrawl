package adapter

import (
	"context"
	"errors"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/granola/api"
	"github.com/TheAngryPit/meetcrawl/internal/granola/archive"
	"github.com/TheAngryPit/meetcrawl/internal/granola/config"
	"github.com/TheAngryPit/meetcrawl/internal/localfiles"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if a.SourceDir == "" {
		if strings.TrimSpace(a.Config.DBPath) == "" || a.Config.DBPath == ":memory:" || strings.HasPrefix(a.Config.DBPath, "file:") {
			return material.Report{}, errors.New("granola sync requires an archive filesystem path")
		}
		if a.FixtureDir == "" && a.Secrets == nil {
			return material.Report{}, errors.New("granola secret provider required")
		}
		client, err := api.New(ctx, a.Config, a.FixtureDir, api.Deps{Secrets: a.Secrets, APIKeyRef: a.Config.APIKeyRef})
		if err != nil {
			return material.Report{}, err
		}
		files, ok := client.(api.FileClient)
		if !ok {
			return material.Report{}, errors.New("granola file client unavailable")
		}
		if err := config.EnsureDirs(a.Config); err != nil {
			return material.Report{}, err
		}
		store, err := archive.Open(ctx, a.Config.DBPath)
		if err != nil {
			return material.Report{}, err
		}
		defer store.Close()
		return store.CaptureFiles(ctx, func(sink *material.Capture) error { return files.CaptureFiles(ctx, sink, a.IncludePrivate) })
	}
	if a.FixtureDir != "" || a.IncludePrivate {
		return material.Report{}, errors.New("file sync requires only a source directory")
	}
	cfg := a.Config
	paths := localfiles.Paths{DBPath: cfg.DBPath, CacheDir: cfg.CacheDir, LogDir: cfg.LogDir}
	return localfiles.Scan(ctx, a.SourceDir, paths, func() (localfiles.Store, error) {
		if err := config.EnsureDirs(cfg); err != nil {
			return nil, err
		}
		return archive.Open(ctx, cfg.DBPath)
	})
}
