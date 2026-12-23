package adapter

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/pocket/config"
)

func TestSyntheticAudioCaptureAndRepeat(t *testing.T) {
	db := filepath.Join(t.TempDir(), "pocket.db")
	a := Adapter{Config: config.Config{DBPath: db}, FixtureDir: "../../../testdata/fixtures/pocket/supported"}
	for i := 0; i < 2; i++ {
		report, err := a.SyncFiles(context.Background())
		if err != nil || report.State != "complete" || report.Captured != 1 || report.Unchanged != i {
			t.Fatalf("report %+v: %v", report, err)
		}
	}
	s, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var content []byte
	if err := s.QueryRow(`select data from file_chunks where ordinal=0`).Scan(&content); err != nil || string(content) != "ID3\x03synthetic pocket audio" {
		t.Fatalf("audio %q: %v", content, err)
	}
}

func TestAudioFixtureRejectsLinkedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"version":1,"meetings":[{"id":"one","started_at":"2025-01-01T00:00:00Z","transcript_path":"x"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audio-one.json"), []byte(`{"success":true,"data":{"url":"https://invalid.example/audio"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("audio-one.json", filepath.Join(dir, "audio-one.mp3")); err != nil {
		t.Fatal(err)
	}
	a := Adapter{Config: config.Config{DBPath: filepath.Join(t.TempDir(), "db")}, FixtureDir: dir}
	report, err := a.SyncFiles(context.Background())
	if err == nil || report.Invalid != 1 || report.Captured != 0 {
		t.Fatalf("report %+v: %v", report, err)
	}
}
