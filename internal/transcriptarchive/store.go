package archive

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/source"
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

func (s *Store) BackfillContext(ctx context.Context) context.Context {
	return history.WithCheckpoints(ctx, s.inner.DB())
}
func (s *Store) Close() error {
	if s == nil || s.inner == nil {
		return nil
	}
	return s.inner.Close()
}

func (s *Store) ReplaceArtifacts(ctx context.Context, artifacts []StoredArtifact, counts source.CaptureCounts, crawlerVersion string, finishedAt time.Time) error {
	return s.ReplaceScopedArtifacts(ctx, artifacts, counts, crawlerVersion, finishedAt, "")
}

func (s *Store) ReplaceScopedArtifacts(ctx context.Context, artifacts []StoredArtifact, counts source.CaptureCounts, crawlerVersion string, finishedAt time.Time, prefix string) error {
	return s.inner.WithTx(ctx, func(tx *sql.Tx) error {
		if prefix != "" {
			mismatch := errors.New("source account changed; use a separate archive")
			for _, row := range artifacts {
				if !strings.HasPrefix(row.Artifact.Identity.SourceID, prefix) {
					return mismatch
				}
			}
			var mixed bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM artifacts WHERE instr(source_id,?) != 1)", prefix).Scan(&mixed); err != nil {
				return err
			}
			if mixed {
				return mismatch
			}
		}
		return history.ReplaceTranscriptArtifacts(ctx, tx, artifacts, counts, crawlerVersion, finishedAt)
	})
}
