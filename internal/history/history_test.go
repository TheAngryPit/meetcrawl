package history

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestUpsertArtifactPreservesPriorPrivacyScopedStateIdempotently(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	_, err = db.Exec(`create table artifacts (
source_id text primary key, source_revision text, fidelity text, privacy_class text,
normalized_text text, content_hash text, provenance_hash text, window_start text,
window_end text, language text, calendar_event_id text, participants text,
ingest_flags text not null default '', updated_at text)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	old := ArtifactRow{SourceID: "artifact-1", SourceRevision: "rev-1", Fidelity: "transcript",
		PrivacyClass: "restricted", NormalizedText: "synthetic original", ContentHash: "hash-1",
		ProvenanceHash: "prov-1", WindowStart: "start", WindowEnd: "end", Language: "pt-PT",
		CalendarEventID: "event-1", Participants: "[]", IngestFlags: "captured", HasIngestFlags: true,
		UpdatedAt: "time-1"}
	newer := old
	newer.SourceRevision = "rev-2"
	newer.NormalizedText = "synthetic edit"
	newer.ContentHash = "hash-2"
	newer.ProvenanceHash = "prov-2"
	newer.UpdatedAt = "time-2"
	for i := 0; i < 2; i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		row := newer
		if i == 0 {
			row = old
		}
		if err := UpsertArtifact(ctx, tx, row); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	metadataEdit := newer
	metadataEdit.PrivacyClass = "shareable"
	metadataEdit.UpdatedAt = "time-3"
	for i := 0; i < 2; i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := UpsertArtifact(ctx, tx, metadataEdit); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var text, privacy, revision string
	var flags string
	if err := db.QueryRow(`select count(*) from artifact_revisions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`select normalized_text, privacy_class, source_revision, ingest_flags from artifact_revisions where source_id = 'artifact-1' and source_revision = 'rev-1'`).Scan(&text, &privacy, &revision, &flags); err != nil {
		t.Fatal(err)
	}
	if count != 2 || text != "synthetic original" || privacy != "restricted" || revision != "rev-1" || flags != "captured" {
		t.Fatalf("revision snapshot = (%d, %q, %q, %q, %q), want content and metadata revisions with old privacy/flags", count, text, privacy, revision, flags)
	}
	var metadataPrivacy string
	if err := db.QueryRow(`select privacy_class from artifact_revisions where source_id = 'artifact-1' and source_revision = 'rev-2'`).Scan(&metadataPrivacy); err != nil {
		t.Fatal(err)
	}
	if metadataPrivacy != "restricted" {
		t.Fatalf("metadata revision privacy = %q, want restricted", metadataPrivacy)
	}
}
