package adapter

import (
	"context"
	"errors"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/gmeet/api"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/archive"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/config"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if a.FixtureDir != "" {
		return material.Report{}, errors.New("file sync does not support fixtures")
	}
	if strings.TrimSpace(a.Config.DBPath) == "" || a.Config.DBPath == ":memory:" || strings.HasPrefix(a.Config.DBPath, "file:") {
		return material.Report{}, errors.New("file sync requires an archive filesystem path")
	}
	client, err := api.NewLive(ctx, a.Config)
	if err != nil {
		return material.Report{}, errors.New("drive: cannot initialize client")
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
		return client.CaptureFiles(ctx, a.Config.MeetFolderRoots, a.Config.IncludePDFAttachments, sink)
	})
}
