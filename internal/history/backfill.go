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
	ctx, closeStore, err := BeginBackfill(ctx, path, open)
	if err != nil {
		return nil, 0, err
	}
	defer closeStore()
	return collect(ctx)
}

func BeginBackfill[S checkpointStore](ctx context.Context, path string, open func(context.Context, string) (S, error)) (context.Context, func(), error) {
	if ctx.Value(backfillKey{}) != true {
		return ctx, func() {}, nil
	}
	store, err := open(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	return store.BackfillContext(ctx), func() { store.Close() }, nil
}

func WithCheckpoints(ctx context.Context, db *sql.DB) context.Context {
	return context.WithValue(ctx, backfillKey{}, db)
}

func summaryHash(summary any) (string, error) {
	b, err := json.Marshal(summary)
	return fmt.Sprintf("%x", sha256.Sum256(b)), err
}

func FetchTranscript[T any](ctx context.Context, summary any, id string, fetch func(context.Context, string) ([]T, error)) ([]T, error) {
	raw, err := PendingTranscript(ctx, summary, id)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return fetch(ctx, id)
	}
	var rows []T
	if json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
		return nil, fmt.Errorf("invalid transcript checkpoint")
	}
	return rows, nil
}

func PendingTranscript(ctx context.Context, summary any, id string) ([]byte, error) {
	row, err := PendingOriginal(ctx, summary, id)
	if row == nil {
		return nil, err
	}
	return row.Bytes, nil
}

func PendingOriginal(ctx context.Context, summary any, id string) (*OriginalRecord, error) {
	db, _ := ctx.Value(backfillKey{}).(*sql.DB)
	if db == nil {
		return nil, nil
	}
	key, err := summaryHash(summary)
	if err != nil {
		return nil, err
	}
	var raw []byte
	var digest, revision, contentType string
	err = db.QueryRowContext(ctx, `select p.content_hash,o.content,o.source_revision,o.content_type from pending_transcripts p
 left join originals o using(source_id,source_revision,content_hash)
 where p.source_id=? and p.summary_hash=?`, id, key).Scan(&digest, &raw, &revision, &contentType)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		return nil, fmt.Errorf("invalid transcript checkpoint")
	}
	return &OriginalRecord{SourceID: id, Revision: revision, ContentType: contentType, Bytes: raw, ContentHash: digest}, nil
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
