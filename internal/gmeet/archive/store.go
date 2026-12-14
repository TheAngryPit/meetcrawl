package archive

import (
	"context"
	"database/sql"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	"github.com/openclaw/crawlkit/state"
	ckstore "github.com/openclaw/crawlkit/store"
)

type Store struct {
	inner *ckstore.Store
}

type StoredArtifact struct {
	Artifact        source.Artifact
	CalendarEventID string
	Participants    string
	IngestFlags     string
}

type Status struct {
	Artifacts int
	SyncRuns  int
	LastSync  time.Time
	DBPath    string
}

type SearchHit struct {
	SourceID       string `json:"source_id"`
	Fidelity       string `json:"fidelity"`
	Snippet        string `json:"snippet"`
	SourceRevision string `json:"source_revision,omitempty"`
}

func Open(ctx context.Context, path string) (*Store, error) {
	inner, err := ckstore.Open(ctx, ckstore.Options{
		Path:          path,
		Schema:        Schema,
		SchemaVersion: SchemaVersion,
		MaxOpenConns:  1,
		MaxIdleConns:  1,
	})
	if err != nil {
		return nil, err
	}
	if err := state.EnsureSchema(ctx, inner.DB()); err != nil {
		_ = inner.Close()
		return nil, err
	}
	if err := history.EnsureSchema(ctx, inner.DB()); err != nil {
		_ = inner.Close()
		return nil, err
	}
	if err := history.EnsureOriginalsSchema(ctx, inner.DB()); err != nil {
		_ = inner.Close()
		return nil, err
	}
	return &Store{inner: inner}, nil
}

func (s *Store) Close() error {
	if s == nil || s.inner == nil {
		return nil
	}
	return s.inner.Close()
}

func (s *Store) ReplaceArtifactsAndOriginals(ctx context.Context, artifacts []StoredArtifact, originals []history.OriginalRecord, crawlerVersion string, finishedAt time.Time) error {
	return s.inner.WithTx(ctx, func(tx *sql.Tx) error {
		updated := finishedAt.UTC().Format(time.RFC3339Nano)
		for _, stored := range artifacts {
			artifact := stored.Artifact
			if err := artifact.Validate(); err != nil {
				return err
			}
			prov, err := source.ProvenanceForArtifact(artifact, crawlerVersion)
			if err != nil {
				return err
			}
			windowStart := ""
			if !artifact.Window.Start.IsZero() {
				windowStart = artifact.Window.Start.UTC().Format(time.RFC3339Nano)
			}
			windowEnd := ""
			if !artifact.Window.End.IsZero() {
				windowEnd = artifact.Window.End.UTC().Format(time.RFC3339Nano)
			}
			row := history.ArtifactRow{
				SourceID: artifact.SourceID, SourceRevision: artifact.SourceRevision,
				Fidelity: artifact.Fidelity.String(), PrivacyClass: string(artifact.Privacy),
				NormalizedText: artifact.NormalizedText, ContentHash: source.ContentHash(artifact.NormalizedText),
				ProvenanceHash: prov, WindowStart: windowStart, WindowEnd: windowEnd,
				Language: artifact.Language, CalendarEventID: stored.CalendarEventID,
				Participants: stored.Participants, UpdatedAt: updated, IngestFlags: stored.IngestFlags, HasIngestFlags: true,
			}
			if err := history.UpsertArtifact(ctx, tx, row); err != nil {
				return err
			}
		}
		if err := history.InsertOriginals(ctx, tx, originals, updated); err != nil {
			return err
		}
		return nil
	})
}

type DriveFileRecord struct {
	FileID       string
	RevisionID   string
	ModifiedTime string
}

func (s *Store) ReplaceDriveFiles(ctx context.Context, files []DriveFileRecord, finishedAt time.Time) error {
	return s.inner.WithTx(ctx, func(tx *sql.Tx) error {
		if len(files) == 0 {
			return nil
		}
		stmt, err := tx.PrepareContext(ctx, `
insert into drive_files(file_id, revision_id, modified_time, updated_at)
values (?, ?, ?, ?)
on conflict(file_id) do update set
  revision_id = excluded.revision_id,
  modified_time = excluded.modified_time,
  updated_at = excluded.updated_at
where drive_files.revision_id is not excluded.revision_id
   or drive_files.modified_time is not excluded.modified_time
`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		updated := finishedAt.UTC().Format(time.RFC3339Nano)
		for _, f := range files {
			if _, err := stmt.ExecContext(ctx, f.FileID, f.RevisionID, f.ModifiedTime, updated); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) RecordSyncRun(ctx context.Context, code, detail string, artifactCount int, finishedAt time.Time) error {
	_, err := s.inner.DB().ExecContext(ctx, `
insert into sync_runs(code, detail, artifact_count, finished_at)
values (?, ?, ?, ?)
`, code, detail, artifactCount, finishedAt.UTC().Format(time.RFC3339Nano))
	return err
}
