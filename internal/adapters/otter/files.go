package otter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/transcriptarchive"
)

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	token, err := a.token(ctx)
	if err != nil {
		return material.Report{}, err
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return material.Report{}, err
	}
	defer store.Close()
	return store.CaptureFiles(ctx, func(sink *material.Capture) error {
		err := a.list(ctx, token, func(item conversation) error {
			id := item.ID
			body, err := a.read(ctx, token, "/conversations/"+url.PathEscape(id)+"/audio", "audio-"+id+".json")
			if err != nil {
				var status statusError
				switch {
				case errors.Is(err, statusError(http.StatusTooManyRequests)):
					sink.Skip(material.Failed)
					return err
				case errors.As(err, &status) && int(status) == http.StatusNotFound:
					sink.Skip(material.Missing)
				case errors.As(err, &status) && (int(status) == http.StatusForbidden || int(status) == http.StatusUnauthorized):
					sink.Skip(material.DownloadDenied)
				default:
					sink.Skip(material.Failed)
				}
				return nil
			}
			var audio struct {
				Data *struct {
					URL *string `json:"url"`
				} `json:"data"`
			}
			if json.Unmarshal(body, &audio) != nil || audio.Data == nil {
				sink.Skip(material.Invalid)
				return nil
			}
			if audio.Data.URL == nil || strings.TrimSpace(*audio.Data.URL) == "" {
				sink.Skip(material.Unavailable)
				return nil
			}
			if a.FixtureDir != "" {
				a.captureFixture(sink, id)
				return nil
			}
			sink.Download(ctx, "otter", id, "audio", audio.Data.URL)
			return nil
		})
		if err != nil {
			sink.ListingFailed()
		}
		return err
	})
}

func (a Adapter) captureFixture(sink *material.Capture, id string) {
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
