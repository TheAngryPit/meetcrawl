package adapter

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/fathom/config"
)

func TestSyntheticRecordingCapturedAndVerified(t *testing.T) {
	dir := t.TempDir()
	fixture, err := filepath.Abs("../../../testdata/fixtures/fathom/supported")
	if err != nil {
		t.Fatal(err)
	}
	a := Adapter{Config: config.Config{DBPath: filepath.Join(dir, "archive.db")}, FixtureDir: fixture}
	report, err := a.SyncFiles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Captured != 1 || report.Listed != 1 || report.Bytes == 0 {
		t.Fatalf("report %+v", report)
	}
	report, err = a.SyncFiles(context.Background())
	if err != nil || report.Unchanged != 1 {
		t.Fatalf("repeat %+v %v", report, err)
	}
}

func TestFixtureRejectsLinkedManifest(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "fixture")
	if err := os.Mkdir(fixture, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../testdata/fixtures/fathom/supported/manifest.json", filepath.Join(fixture, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	a := Adapter{Config: config.Config{DBPath: filepath.Join(dir, "archive.db")}, FixtureDir: fixture}
	report, err := a.SyncFiles(context.Background())
	if err == nil || !report.ListingFailed {
		t.Fatalf("report %+v error %v", report, err)
	}
}
