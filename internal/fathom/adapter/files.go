package adapter

import (
	"context"
	"errors"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/fathom/api"
	"github.com/TheAngryPit/meetcrawl/internal/fathom/archive"
	"github.com/TheAngryPit/meetcrawl/internal/fathom/config"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if strings.TrimSpace(a.Config.DBPath) == "" || a.Config.DBPath == ":memory:" || strings.HasPrefix(a.Config.DBPath, "file:") {
		return material.Report{}, errors.New("file sync requires an archive filesystem path")
	}
	if a.FixtureDir == "" && a.Secrets == nil {
		return material.Report{}, errors.New("fathom: secret provider required")
	}
	var client api.Client
	var err error
	if a.FixtureDir == "" {
		client, err = api.New(ctx, a.Config, "", api.Deps{Secrets: a.Secrets, APIKeyRef: a.Config.APIKeyRef})
	}
	if err != nil {
		return material.Report{}, errors.New("fathom: cannot initialize client")
	}
	if err = config.EnsureDirs(a.Config); err != nil {
		return material.Report{}, err
	}
	store, err := archive.Open(ctx, a.Config.DBPath)
	if err != nil {
		return material.Report{}, err
	}
	defer store.Close()
	return store.CaptureFiles(ctx, func(sink *material.Capture) error {
		if a.FixtureDir != "" {
			return api.CaptureFixtureFiles(ctx, a.FixtureDir, sink)
		}
		return client.(*api.LiveClient).CaptureRecordings(ctx, sink)
	})
}
