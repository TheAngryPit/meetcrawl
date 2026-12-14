package history

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestInsertOriginalsPreservesDistinctSourceRevisions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := EnsureOriginalsSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		record := OriginalRecord{SourceID: "doc-1", Revision: "rev-1", ContentType: "text/plain", Bytes: []byte("synthetic original")}
		if i == 2 {
			record.Revision = "rev-2"
			record.Bytes = []byte("synthetic revised original")
		}
		if err := InsertOriginals(ctx, tx, []OriginalRecord{record}, "2026-12-14T00:00:00Z"); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, `select count(*) from originals where source_id = ?`, "doc-1").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("original revisions = %d, want 2", count)
	}
	var bytes []byte
	if err := db.QueryRowContext(ctx, `select content from originals where source_id = ? and source_revision = ?`, "doc-1", "rev-1").Scan(&bytes); err != nil {
		t.Fatal(err)
	}
	if string(bytes) != "synthetic original" {
		t.Fatalf("revision bytes = %q", bytes)
	}
}

func TestOriginalsWithoutRevisionUseContentHash(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err := EnsureOriginalsSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, text := range []string{"first", "updated", "updated"} {
		r := OriginalRecord{SourceID: "note", ContentType: "text/plain", Bytes: []byte(text)}
		if err := InsertOriginals(ctx, tx, []OriginalRecord{r}, "2026-12-14T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := tx.QueryRowContext(ctx, "select count(*) from originals where source_revision = ''").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("saved %d versions, want 2", n)
	}
}
