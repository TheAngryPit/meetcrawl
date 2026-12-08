package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meet/cli"
)

func TestSyncTextOutputSaysWhatWasSkipped(t *testing.T) {
	syncAllHome(t)
	fixture := t.TempDir()
	manifest := `{"version":1,"notes":[{"id":"not_synthetic00001","title":"Synthetic standup","created_at":"2026-01-15T14:00:00Z","updated_at":"2026-01-15T14:30:00Z","start_datetime":"2026-01-15T14:00:00Z","end_datetime":"2026-01-15T14:30:00Z","transcript_path":"spoken.json","calendar_event":{"calendar_event_id":"cal-synthetic-granola-001"}},{"id":"not_synthetic00002","title":"Synthetic standup","created_at":"2026-01-15T14:00:00Z","updated_at":"2026-01-15T14:30:00Z","start_datetime":"2026-01-15T14:00:00Z","end_datetime":"2026-01-15T14:30:00Z","transcript_path":"silent.json","calendar_event":{"calendar_event_id":"cal-synthetic-granola-001"}}]}`
	files := map[string]string{
		"manifest.json": manifest,
		"spoken.json":   `[{"speaker":{"source":"microphone"},"text":"synthetic line","start_time":"2026-01-02T10:00:01Z","end_time":"2026-01-02T10:00:02Z"}]`,
		"silent.json":   `[]`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	app := cli.App{Stdout: &out, Stderr: &bytes.Buffer{}}
	if err := app.Run(context.Background(), []string{"sync", "--source", "granola", "--fixture", fixture}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !strings.Contains(out.String(), "detail: skipped 1 notes without a transcript") {
		t.Fatalf("output does not say a note was skipped:\n%s", out.String())
	}
}
