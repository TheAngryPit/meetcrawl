// Package history keeps prior artifact states in the source archive that owns them.
package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strings"
)

const schema = `
create table if not exists artifact_revisions (
  source_id text not null,
  source_revision text not null default '',
  state_hash text not null,
  fidelity text not null,
  privacy_class text not null,
  normalized_text text not null,
  content_hash text not null,
  provenance_hash text not null,
  window_start text,
  window_end text,
  language text not null default '',
  calendar_event_id text,
  participants text,
  ingest_flags text not null default '',
  updated_at text not null,
  primary key (source_id, source_revision, content_hash, state_hash)
);
create index if not exists idx_artifact_revisions_source on artifact_revisions(source_id);
`

func EnsureSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, schema)
	return err
}

// ArtifactRow is the archive-independent shape used by source store upserts.
type ArtifactRow struct {
	SourceID, SourceRevision, Fidelity, PrivacyClass, NormalizedText string
	ContentHash, ProvenanceHash, WindowStart, WindowEnd, Language    string
	CalendarEventID, Participants, IngestFlags, UpdatedAt            string
	HasIngestFlags                                                   bool
}

func UpsertArtifact(ctx context.Context, tx *sql.Tx, row ArtifactRow) error {
	var old ArtifactRow
	var oldCalendar, oldParticipants sql.NullString
	query := `select source_revision, fidelity, privacy_class, normalized_text, content_hash,
provenance_hash, coalesce(window_start, ''), coalesce(window_end, ''), language,
coalesce(calendar_event_id, ''), coalesce(participants, ''), updated_at
from artifacts where source_id = ?`
	var scan []any
	scan = []any{&old.SourceRevision, &old.Fidelity, &old.PrivacyClass, &old.NormalizedText,
		&old.ContentHash, &old.ProvenanceHash, &old.WindowStart, &old.WindowEnd, &old.Language,
		&oldCalendar, &oldParticipants, &old.UpdatedAt}
	if row.HasIngestFlags {
		query = `select source_revision, fidelity, privacy_class, normalized_text, content_hash,
provenance_hash, coalesce(window_start, ''), coalesce(window_end, ''), language,
coalesce(calendar_event_id, ''), coalesce(participants, ''), updated_at, coalesce(ingest_flags, '')
from artifacts where source_id = ?`
		scan = append(scan, &old.IngestFlags)
	}
	err := tx.QueryRowContext(ctx, query, row.SourceID).Scan(scan...)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil {
		old.SourceID = row.SourceID
		old.CalendarEventID = oldCalendar.String
		old.Participants = oldParticipants.String
		oldState := stateHash(old)
		if oldState == stateHash(row) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `insert or ignore into artifact_revisions(
source_id, source_revision, state_hash, fidelity, privacy_class, normalized_text,
content_hash, provenance_hash, window_start, window_end, language, calendar_event_id,
participants, ingest_flags, updated_at) values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			old.SourceID, old.SourceRevision, oldState, old.Fidelity, old.PrivacyClass, old.NormalizedText,
			old.ContentHash, old.ProvenanceHash, old.WindowStart, old.WindowEnd, old.Language,
			nullValue(old.CalendarEventID), nullValue(old.Participants), old.IngestFlags, old.UpdatedAt); err != nil {
			return err
		}
	}
	columns := `source_id, fidelity, source_revision, privacy_class, normalized_text, content_hash,
provenance_hash, window_start, window_end, language, calendar_event_id, participants, updated_at`
	values := []any{row.SourceID, row.Fidelity, row.SourceRevision, row.PrivacyClass, row.NormalizedText,
		row.ContentHash, row.ProvenanceHash, row.WindowStart, row.WindowEnd, row.Language,
		nullValue(row.CalendarEventID), nullValue(row.Participants), row.UpdatedAt}
	updates := `fidelity=excluded.fidelity, source_revision=excluded.source_revision, privacy_class=excluded.privacy_class,
normalized_text=excluded.normalized_text, content_hash=excluded.content_hash, provenance_hash=excluded.provenance_hash,
window_start=excluded.window_start, window_end=excluded.window_end, language=excluded.language,
calendar_event_id=excluded.calendar_event_id, participants=excluded.participants, updated_at=excluded.updated_at`
	if row.HasIngestFlags {
		columns += `, ingest_flags`
		values = append(values, row.IngestFlags)
		updates += `, ingest_flags=excluded.ingest_flags`
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(values)), ",")
	_, err = tx.ExecContext(ctx, `insert into artifacts(`+columns+`) values (`+marks+`) on conflict(source_id) do update set `+updates, values...)
	return err
}

func stateHash(row ArtifactRow) string {
	fields := []string{row.SourceRevision, row.Fidelity, row.PrivacyClass, row.NormalizedText, row.ContentHash,
		row.ProvenanceHash, row.WindowStart, row.WindowEnd, row.Language, row.CalendarEventID,
		row.Participants, row.IngestFlags}
	h := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(h[:])
}

func nullValue(v string) any {
	if v == "" {
		return nil
	}
	return v
}
