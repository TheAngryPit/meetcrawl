package zoom_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/zoom"
	"github.com/TheAngryPit/meetcrawl/internal/recovery"
)

func TestOriginalsExport(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "archive.db")
	fixtures := filepath.Join("..", "..", "..", "testdata", "fixtures", "zoom", "supported")
	a := zoom.Adapter{DBPath: db, FixtureDir: fixtures}
	if _, err := a.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncFiles(ctx); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "export")
	n, err := recovery.Export(ctx, db, out)
	if err != nil || n != 2 {
		t.Fatalf("export %d %v", n, err)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(fixtures, "transcript.vtt"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ent := range entries {
		b, e := os.ReadFile(filepath.Join(out, ent.Name()))
		if e == nil && bytes.Equal(b, original) {
			found = true
		}
	}
	if !found {
		t.Fatal("export did not preserve original VTT bytes")
	}
}
