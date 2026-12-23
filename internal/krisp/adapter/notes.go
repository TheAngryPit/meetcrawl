package adapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/krisp/api"
	"github.com/TheAngryPit/meetcrawl/internal/krisp/archive"
	"github.com/TheAngryPit/meetcrawl/internal/krisp/config"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func (a Adapter) syncNotes(ctx context.Context) (material.Report, error) {
	if strings.TrimSpace(a.Config.DBPath) == "" || a.Config.DBPath == ":memory:" || strings.HasPrefix(a.Config.DBPath, "file:") {
		return material.Report{}, errors.New("krisp sync requires an archive filesystem path")
	}
	if a.FixtureDir == "" && a.Secrets == nil {
		return material.Report{}, errors.New("krisp secret provider required")
	}
	client, err := api.New(ctx, a.Config, a.FixtureDir, api.Deps{Secrets: a.Secrets, APIKeyRef: a.Config.APIKeyRef})
	if err != nil {
		return material.Report{}, err
	}
	notes, ok := client.(api.NotesClient)
	if !ok {
		return material.Report{}, errors.New("krisp notes client unavailable")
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
		return material.VisitRecordings(sink, meetings, func(m api.MeetingForSync) string { return m.Summary.ID }, func(m api.MeetingForSync) error {
			raw, err := notes.Notes(ctx, m.Summary.ID)
			if err != nil {
				var auth *api.AuthError
				switch {
				case errors.Is(err, source.ErrHTTPNotFound):
					sink.Skip(material.Missing)
				case errors.As(err, &auth):
					sink.Skip(material.DownloadDenied)
				case errors.Is(err, api.ErrNotesSchema):
					sink.Skip(material.Invalid)
				default:
					sink.Skip(material.Failed)
				}
				return nil
			}
			if len(raw) == 0 {
				sink.Skip(material.Unavailable)
				return nil
			}
			digest := sha256.Sum256(raw)
			return sink.Add(material.File{SourceID: m.Summary.ID, AssetID: "notes", Revision: fmt.Sprintf("sha256:%x", digest), Name: "notes.json", Kind: "attachment", ContentType: "application/json", Size: int64(len(raw))}, bytes.NewReader(raw))
		})
	})
}
