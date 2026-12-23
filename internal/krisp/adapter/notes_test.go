package adapter

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/krisp/config"
)

func TestSyncNotesCapturesAndRetainsVersions(t *testing.T) {
	fixture := t.TempDir()
	for _, name := range []string{"manifest.json", "notes-019a4988d3f4755ea05e0ad1c5a1eaea.json"} {
		data, err := os.ReadFile(filepath.Join("../../../testdata/fixtures/krisp/supported", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixture, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	db := filepath.Join(t.TempDir(), "krisp.db")
	a := Adapter{Config: config.Config{DBPath: db}, FixtureDir: fixture}
	for i := 0; i < 2; i++ {
		report, err := a.syncNotes(context.Background())
		if err != nil || report.State != "complete" || report.Captured != 1 || report.Unchanged != i {
			t.Fatalf("report=%+v err=%v", report, err)
		}
	}
	updated := `{"id":"019a4988d3f4755ea05e0ad1c5a1eaea","notes":{"blocks":[{"type":"paragraph","text":"Synthetic revised notes"}]}}`
	if err := os.WriteFile(filepath.Join(fixture, "notes-019a4988d3f4755ea05e0ad1c5a1eaea.json"), []byte(updated), 0600); err != nil {
		t.Fatal(err)
	}
	if report, err := a.syncNotes(context.Background()); err != nil || report.Captured != 1 || report.Unchanged != 0 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	database, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var count int
	if err := database.QueryRow("select count(*) from file_captures where asset_id='notes' and content_type='application/json'").Scan(&count); err != nil || count != 2 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestSyncNotesRejectsLinkedFixture(t *testing.T) {
	fixture := t.TempDir()
	data, err := os.ReadFile("../../../testdata/fixtures/krisp/supported/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture, "manifest.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("manifest.json", filepath.Join(fixture, "notes-019a4988d3f4755ea05e0ad1c5a1eaea.json")); err != nil {
		t.Fatal(err)
	}
	a := Adapter{Config: config.Config{DBPath: filepath.Join(t.TempDir(), "krisp.db")}, FixtureDir: fixture}
	if report, err := a.syncNotes(context.Background()); err == nil || report.Captured != 0 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}
