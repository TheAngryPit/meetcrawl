package adapter

import (
	"context"
	"errors"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/circleback/api"
	"github.com/TheAngryPit/meetcrawl/internal/circleback/archive"
	"github.com/TheAngryPit/meetcrawl/internal/circleback/config"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if a.FixtureDir != "" {
		return material.Report{}, errors.New("file sync does not support fixtures")
	}
	if strings.TrimSpace(a.Config.DBPath) == "" || a.Config.DBPath == ":memory:" || strings.HasPrefix(a.Config.DBPath, "file:") {
		return material.Report{}, errors.New("file sync requires an archive filesystem path")
	}
	if a.Secrets == nil {
		return material.Report{}, errors.New("circleback: secret provider required")
	}
	client, err := api.NewAuthorized(ctx, a.Config, api.Deps{Secrets: a.Secrets, APIKeyRef: a.Config.APIKeyRef})
	if err != nil {
		return material.Report{}, errors.New("circleback: cannot initialize client")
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
		return client.CaptureRecordings(ctx, sink)
	})
}
