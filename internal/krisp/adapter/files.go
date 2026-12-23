package adapter

import (
	"context"
	"errors"

	"github.com/TheAngryPit/meetcrawl/internal/krisp/archive"
	"github.com/TheAngryPit/meetcrawl/internal/krisp/config"
	"github.com/TheAngryPit/meetcrawl/internal/localfiles"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if a.SourceDir == "" {
		return a.syncNotes(ctx)
	}
	if a.FixtureDir != "" {
		return material.Report{}, errors.New("file sync requires only a source directory")
	}
	cfg := a.Config
	paths := localfiles.Paths{DBPath: cfg.DBPath, CacheDir: cfg.CacheDir, LogDir: cfg.LogDir}
	return localfiles.ScanKrisp(ctx, a.SourceDir, paths, func() (localfiles.Store, error) {
		if err := config.EnsureDirs(cfg); err != nil {
			return nil, err
		}
		return archive.Open(ctx, cfg.DBPath)
	})
}
