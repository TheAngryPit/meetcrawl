package adapter

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/granola/config"
)

func TestSyntheticNoteFilesPrivateOptIn(t *testing.T) {
	fixtureDir := "../../../testdata/fixtures/granola/supported"
	for _, include := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "private"}[include], func(t *testing.T) {
			dbpath := filepath.Join(t.TempDir(), "archive.db")
			a := Adapter{Config: config.Config{DBPath: dbpath}, FixtureDir: fixtureDir, IncludePrivate: include}
			for attempt := 0; attempt < 2; attempt++ {
				r, err := a.SyncFiles(context.Background())
				want := 4
				if include {
					want = 6
				}
				if err != nil || r.Captured != want || r.Unchanged != attempt*want {
					t.Fatalf("report %+v: %v", r, err)
				}
			}
			db, err := sql.Open("sqlite", dbpath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var count int
			if err := db.QueryRow(`select count(*) from file_captures where asset_id='private-notes.md'`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if (count == 1) != include {
				t.Fatalf("private notes count %d", count)
			}
			var metadata string
			if err := db.QueryRow(`select cast(data as text) from file_chunks where cast(data as text) like '%Synthetic image description%'`).Scan(&metadata); err != nil {
				t.Fatalf("attachment metadata missing: %v", err)
			}
			var matches int
			if err := db.QueryRow(`select count(*) from file_chunks where cast(data as text) like '%token=synthetic%'`).Scan(&matches); err != nil || matches != 0 {
				t.Fatalf("signed link in archive: %d %v", matches, err)
			}
		})
	}
}

func TestGranolaFilesRejectLinkedFixtures(t *testing.T) {
	dir := t.TempDir()
	manifest, err := os.ReadFile("../../../testdata/fixtures/granola/supported/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("../../../testdata/fixtures/granola/supported/note-not_synthetic00001.json", filepath.Join(dir, "note-not_synthetic00001.json")); err != nil {
		t.Fatal(err)
	}
	a := Adapter{Config: config.Config{DBPath: filepath.Join(t.TempDir(), "archive.db")}, FixtureDir: dir}
	r, err := a.SyncFiles(context.Background())
	if err == nil || !r.ListingFailed {
		t.Fatalf("accepted linked note fixture: %+v %v", r, err)
	}
}
