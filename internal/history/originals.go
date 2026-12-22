package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
)

const originalsSchema = `
create table if not exists pending_transcripts (
 source_id text primary key, summary_hash text not null, source_revision text not null, content_hash text not null
);
create table if not exists originals (
  source_id text not null,
  source_revision text not null,
  content_type text not null,
  content blob not null,
  content_hash text not null,
  updated_at text not null,
  primary key (source_id, source_revision, content_hash)
);
`

type OriginalRecord struct {
	SourceID    string
	Revision    string
	ContentType string
	ContentHash string
	Bytes       []byte
}

func EnsureOriginalsSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, originalsSchema)
	return err
}

func InsertOriginals(ctx context.Context, tx *sql.Tx, records []OriginalRecord, updatedAt string) error {
	stmt, err := tx.PrepareContext(ctx, `
insert or ignore into originals(source_id, source_revision, content_type, content, content_hash, updated_at)
values (?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, record := range records {
		record.SourceID = strings.TrimSpace(record.SourceID)
		record.Revision = strings.TrimSpace(record.Revision)
		record.ContentType = strings.TrimSpace(record.ContentType)
		if record.SourceID == "" || record.ContentType == "" || len(record.Bytes) == 0 {
			return fmt.Errorf("invalid original record for source %q", record.SourceID)
		}
		sum := sha256.Sum256(record.Bytes)
		hash := hex.EncodeToString(sum[:])
		if record.ContentHash != "" && record.ContentHash != hash {
			return fmt.Errorf("original content hash mismatch for source %q", record.SourceID)
		}
		if _, err := stmt.ExecContext(ctx, record.SourceID, record.Revision, record.ContentType, record.Bytes, hash, updatedAt); err != nil {
			return err
		}
	}
	return nil
}
