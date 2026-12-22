package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type backfillKey struct{}

func RequestBackfill(ctx context.Context) context.Context {
	return context.WithValue(ctx, backfillKey{}, true)
}

type checkpointStore interface {
	BackfillContext(context.Context) context.Context
	Close() error
}

func Collect[S checkpointStore](ctx context.Context, path string, open func(context.Context, string) (S, error), collect func(context.Context) ([]StoredArtifact, int, error)) ([]StoredArtifact, int, error) {
	if ctx.Value(backfillKey{}) != true {
		return collect(ctx)
	}
	store, err := open(ctx, path)
	if err != nil {
		return nil, 0, err
	}
	defer store.Close()
	return collect(store.BackfillContext(ctx))
}

func WithCheckpoints(ctx context.Context, db *sql.DB) context.Context {
	return context.WithValue(ctx, backfillKey{}, db)
}

func summaryHash(summary any) (string, error) {
	b, err := json.Marshal(summary)
	return fmt.Sprintf("%x", sha256.Sum256(b)), err
}

func FetchTranscript[T any](ctx context.Context, summary any, id string, fetch func(context.Context, string) ([]T, error)) ([]T, error) {
	db, _ := ctx.Value(backfillKey{}).(*sql.DB)
	if db == nil {
		return fetch(ctx, id)
	}
	key, err := summaryHash(summary)
	if err != nil {
		return nil, err
	}
	var raw []byte
	var digest string
	err = db.QueryRowContext(ctx, `select p.content_hash,o.content from pending_transcripts p
 left join originals o using(source_id,source_revision,content_hash)
 where p.source_id=? and p.summary_hash=?`, id, key).Scan(&digest, &raw)
	if err == sql.ErrNoRows {
		return fetch(ctx, id)
	}
	if err != nil {
		return nil, err
	}
	var rows []T
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != digest || json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
		return nil, fmt.Errorf("invalid transcript checkpoint")
	}
	return rows, nil
}

func StageTranscript(ctx context.Context, summary any, row StoredArtifact) error {
	db, _ := ctx.Value(backfillKey{}).(*sql.DB)
	if db == nil {
		return nil
	}
	if len(row.Originals) != 1 || row.Originals[0].SourceID != row.Artifact.SourceID || row.Originals[0].Revision != row.Artifact.SourceRevision {
		return fmt.Errorf("inconsistent transcript checkpoint")
	}
	if err := row.Artifact.Validate(); err != nil {
		return err
	}
	key, err := summaryHash(summary)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := InsertOriginals(ctx, tx, row.Originals, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	o := row.Originals[0]
	_, err = tx.ExecContext(ctx, `insert or replace into pending_transcripts(source_id,summary_hash,source_revision,content_hash) values(?,?,?,?)`, o.SourceID, key, o.Revision, fmt.Sprintf("%x", sha256.Sum256(o.Bytes)))
	if err != nil {
		return err
	}
	return tx.Commit()
}
