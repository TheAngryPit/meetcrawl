package archive

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/source"
	_ "modernc.org/sqlite"
)

func TestReplaceArtifactsKeepsMissingRowsAndRecordsChangedRevisionOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "archive.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	finished := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	initial := []StoredArtifact{
		{Artifact: testArtifact("note-a", "rev-1", "synthetic cobalt meeting")},
		{Artifact: testArtifact("note-b", "rev-1", "synthetic umber meeting")},
	}
	if err := store.ReplaceArtifacts(ctx, initial, "test", finished); err != nil {
		t.Fatal(err)
	}
	edit := []StoredArtifact{{Artifact: testArtifact("note-a", "rev-2", "synthetic orchid meeting")}}
	if err := store.ReplaceArtifacts(ctx, edit, "test", finished.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceArtifacts(ctx, edit, "test", finished.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var artifacts, revisions int
	if err := db.QueryRow(`select count(*) from artifacts`).Scan(&artifacts); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`select count(*) from artifact_revisions`).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if artifacts != 2 || revisions != 1 {
		t.Fatalf("archive rows = %d artifacts, %d revisions; want 2 artifacts and 1 revision", artifacts, revisions)
	}
	var oldText, oldRevision, retainedText string
	if err := db.QueryRow(`select normalized_text, source_revision from artifact_revisions where source_id = 'note-a'`).Scan(&oldText, &oldRevision); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`select normalized_text from artifacts where source_id = 'note-b'`).Scan(&retainedText); err != nil {
		t.Fatal(err)
	}
	if oldText != "synthetic cobalt meeting" || oldRevision != "rev-1" || retainedText != "synthetic umber meeting" {
		t.Fatalf("old revision=(%q, %q), omitted artifact=%q", oldText, oldRevision, retainedText)
	}
}

func testArtifact(id, revision, text string) source.Artifact {
	return source.Artifact{
		Identity:       source.Identity{Kind: source.KindOpenWhispr, SourceID: id},
		SourceRevision: revision,
		Fidelity:       source.FidelityTranscript,
		Privacy:        source.PrivacyRestricted,
		NormalizedText: text,
		Language:       "en",
	}
}
