package api

import (
	"context"
	"errors"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

const mediaListQuery = `query MediaList($limit: Int, $skip: Int) { transcripts(limit: $limit, skip: $skip) { id audio_url video_url } }`

type mediaRow struct {
	ID    string  `json:"id"`
	Audio *string `json:"audio_url"`
	Video *string `json:"video_url"`
}

func (c *LiveClient) CaptureRecordings(ctx context.Context, sink *material.Capture) error {
	seen := map[string]bool{}
	for skip := 0; ; skip += listPageSize {
		var p struct {
			Transcripts []mediaRow `json:"transcripts"`
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := c.postGraphQL(ctx, mediaListQuery, map[string]any{"limit": listPageSize, "skip": skip}, &p); err != nil || p.Transcripts == nil || len(p.Transcripts) > listPageSize {
			sink.ListingFailed()
			return errors.New("fireflies listing failed")
		}
		for _, row := range p.Transcripts {
			if strings.TrimSpace(row.ID) == "" || strings.ContainsAny(row.ID, "\r\n\x00") || seen[row.ID] {
				sink.ListingFailed()
				return errors.New("fireflies invalid or repeated identity")
			}
			seen[row.ID] = true
			sink.Download(ctx, "fireflies", row.ID, "audio", row.Audio)
			sink.Download(ctx, "fireflies", row.ID, "video", row.Video)
		}
		if len(p.Transcripts) < listPageSize {
			return ctx.Err()
		}
	}
}
