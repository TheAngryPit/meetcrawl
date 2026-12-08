package schema_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/whisp/schema"
	_ "modernc.org/sqlite"
)

func copyOpenWhisprFixture(t *testing.T, layout, dst string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "fixtures", "openwhispr", layout, "transcriptions.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDetectDesktopLayout(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "desktop.db")
	copyOpenWhisprFixture(t, "supported", path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	layout, err := schema.DetectNotesLayout(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if layout != schema.LayoutDesktop {
		t.Fatalf("layout = %v, want desktop", layout)
	}
}

func TestDetectIOSLayout(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ios.db")
	copyOpenWhisprFixture(t, "ios-supported", path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	layout, err := schema.DetectNotesLayout(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if layout != schema.LayoutIOS {
		t.Fatalf("layout = %v, want ios", layout)
	}
}

func TestUnsupportedLayoutFailsClosed(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "bad.db")
	copyOpenWhisprFixture(t, "unsupported", path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := schema.DetectNotesLayout(context.Background(), db); err == nil {
		t.Fatal("expected unsupported layout error")
	}
}
