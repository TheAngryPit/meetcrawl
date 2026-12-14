package archive

import (
	"context"
	"database/sql"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/openclaw/crawlkit/state"
	ckstore "github.com/openclaw/crawlkit/store"
)

type Store struct {
	inner *ckstore.Store
}

type StoredArtifact = history.StoredArtifact

type Status struct {
	Artifacts int
	SyncRuns  int
	LastSync  time.Time
	DBPath    string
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

func (s *Store) ReplaceArtifacts(ctx context.Context, artifacts []StoredArtifact, crawlerVersion string, finishedAt time.Time) error {
	return s.inner.WithTx(ctx, func(tx *sql.Tx) error {
		return history.ReplaceTranscriptArtifacts(ctx, tx, artifacts, crawlerVersion, finishedAt)
	})
}

func (s *Store) RecordSyncRun(ctx context.Context, code, detail string, artifactCount int, finishedAt time.Time) error {
	_, err := s.inner.DB().ExecContext(ctx, `
insert into sync_runs(code, detail, artifact_count, finished_at)
values (?, ?, ?, ?)
`, code, detail, artifactCount, finishedAt.UTC().Format(time.RFC3339Nano))
	return err
}
