package adapter

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/pocket/api"
	"github.com/TheAngryPit/meetcrawl/internal/pocket/archive"
	"github.com/TheAngryPit/meetcrawl/internal/pocket/config"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if a.Config.DBPath == "" || a.Config.DBPath == ":memory:" || strings.HasPrefix(a.Config.DBPath, "file:") {
		return material.Report{}, errors.New("pocket sync requires an archive filesystem path")
	}
	if a.FixtureDir == "" && a.Secrets == nil {
		return material.Report{}, errors.New("pocket secret provider required")
	}
	client, err := api.New(ctx, a.Config, a.FixtureDir, api.Deps{Secrets: a.Secrets, APIKeyRef: a.Config.APIKeyRef})
	if err != nil {
		return material.Report{}, err
	}
	audio, ok := client.(api.AudioClient)
	if !ok {
		return material.Report{}, errors.New("pocket audio client unavailable")
	}
	if err := config.EnsureDirs(a.Config); err != nil {
		return material.Report{}, err
	}
	store, err := archive.Open(ctx, a.Config.DBPath)
	if err != nil {
		return material.Report{}, err
	}
	defer store.Close()
	return store.CaptureFiles(ctx, func(sink *material.Capture) error {
		meetings, err := client.ListMeetingsForSync(ctx)
		if err != nil {
			sink.ListingFailed()
			return err
		}
		return material.VisitRecordings(sink, meetings, func(m api.MeetingForSync) string { return m.Summary.ID }, func(meeting api.MeetingForSync) error {
			id := meeting.Summary.ID
			location, err := audio.AudioURL(ctx, id)
			if err != nil {
				var auth *api.AuthError
				switch {
				case errors.Is(err, source.ErrHTTPNotFound):
					sink.Skip(material.Missing)
				case errors.As(err, &auth):
					sink.Skip(material.DownloadDenied)
				case errors.Is(err, api.ErrAudioSchema):
					sink.Skip(material.Invalid)
				default:
					sink.Skip(material.Failed)
				}
				return nil
			}
			if location == "" {
				sink.Skip(material.Unavailable)
				return nil
			}
			if a.FixtureDir != "" {
				a.captureAudioFixture(sink, id)
				return nil
			}
			sink.Download(ctx, "pocket", id, "audio", &location)
			return ctx.Err()
		})
	})
}

func (a Adapter) captureAudioFixture(sink *material.Capture, id string) {
	data, err := fixtureio.Read(a.FixtureDir, "audio-"+id+".mp3", 16<<20)
	if errors.Is(err, os.ErrNotExist) {
		sink.Skip(material.Missing)
		return
	}
	if err != nil || len(data) < 12 || string(data[:3]) != "ID3" || data[3] < 2 || data[3] > 4 {
		sink.Skip(material.Invalid)
		return
	}
	sink.Add(material.File{SourceID: id, AssetID: "audio", Revision: "provider-unspecified", Kind: "recording", ContentType: "audio/mpeg", Size: int64(len(data))}, bytes.NewReader(data))
}
