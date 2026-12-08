package sync_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/granola/config"
	"github.com/TheAngryPit/meetcrawl/internal/granola/sync"
	"github.com/TheAngryPit/meetcrawl/internal/secret"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	ckstore "github.com/openclaw/crawlkit/store"
)

func TestSyncSupportedFixtureStoresCalendarEventID(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repoRoot := mustRepoRoot(t)
	fixtureDir := filepath.Join(repoRoot, "testdata", "fixtures", "granola", "supported")
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "granolacrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{
		FixtureDir:     fixtureDir,
		CrawlerVersion: "granolacrawl-test",
		Secrets:        noSecrets{},
	})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if result.Code != source.OutcomeOK || result.Artifacts != 1 {
		t.Fatalf("result = %+v", result)
	}
	store, err := ckstore.OpenReadOnly(context.Background(), cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var calID string
	err = store.DB().QueryRowContext(context.Background(), `
select coalesce(calendar_event_id, '') from artifacts where source_id = 'not_synthetic00001'
`).Scan(&calID)
	if err != nil {
		t.Fatal(err)
	}
	if calID != "cal-synthetic-granola-001" {
		t.Fatalf("calendar_event_id = %q", calID)
	}
}

func TestMissingSecretFailsClosed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cfg := config.Config{
		Version:   1,
		DBPath:    filepath.Join(root, "granolacrawl.db"),
		CacheDir:  filepath.Join(root, "cache"),
		LogDir:    filepath.Join(root, "logs"),
		APIKeyRef: secret.AccountGranolaAPIKey,
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{
		CrawlerVersion: "granolacrawl-test",
		Secrets:        noSecrets{},
	})
	if err == nil {
		t.Fatal("Run() err = nil, want failure")
	}
	if result.Code != source.OutcomeFailed {
		t.Fatalf("Code = %q", result.Code)
	}
	if _, statErr := os.Stat(cfg.DBPath); statErr == nil {
		t.Fatal("archive created without secret")
	} else if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Stat(db) = %v", statErr)
	}
}

func TestUnsupportedFixtureFailsClosed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repoRoot := mustRepoRoot(t)
	fixtureDir := filepath.Join(repoRoot, "testdata", "fixtures", "granola", "unsupported")
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "granolacrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{
		FixtureDir:     fixtureDir,
		CrawlerVersion: "granolacrawl-test",
		Secrets:        noSecrets{},
	})
	if !sync.IsUnsupportedSchema(err) {
		t.Fatalf("Run() err = %v", err)
	}
	if result.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("Code = %q", result.Code)
	}
	if _, statErr := os.Stat(cfg.DBPath); statErr == nil {
		t.Fatal("archive created on unsupported schema")
	} else if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Stat(db) = %v", statErr)
	}
}

func mustRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

type noSecrets struct{}

func (noSecrets) Resolve(context.Context, string) (string, error) { return "", secret.ErrNotFound }

func writeGranolaFixture(t *testing.T, transcripts ...string) string {
	t.Helper()
	dir := t.TempDir()
	var notes []string
	for i, body := range transcripts {
		name := fmt.Sprintf("%d.json", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, fmt.Sprintf(`{"id":"not_synthetic%05d","created_at":"2026-01-15T14:00:00Z","start_datetime":"2026-01-15T14:00:00Z","transcript_path":%q}`, i, name))
	}
	manifest := fmt.Sprintf(`{"version":1,"notes":[%s]}`, strings.Join(notes, ","))
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const spokenTranscript = `[{"speaker":{"source":"microphone"},"text":"Synthetic line.","start_time":"2026-01-15T14:00:10Z","end_time":"2026-01-15T14:00:40Z"}]`

func TestNoteWithoutTranscriptIsSkipped(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cfg := config.Config{Version: 1, DBPath: filepath.Join(root, "granolacrawl.db"), CacheDir: filepath.Join(root, "cache"), LogDir: filepath.Join(root, "logs")}
	result, err := sync.Run(context.Background(), cfg, sync.Options{FixtureDir: writeGranolaFixture(t, "[]", spokenTranscript), Secrets: noSecrets{}})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if result.Artifacts != 1 || result.Outcome.Detail != "skipped 1 notes without a transcript" {
		t.Fatalf("result = %+v, detail %q", result, result.Outcome.Detail)
	}
}

func TestNoTranscriptAtAllKeepsTheArchive(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cfg := config.Config{Version: 1, DBPath: filepath.Join(root, "granolacrawl.db"), CacheDir: filepath.Join(root, "cache"), LogDir: filepath.Join(root, "logs")}
	if _, err := sync.Run(context.Background(), cfg, sync.Options{FixtureDir: writeGranolaFixture(t, spokenTranscript), Secrets: noSecrets{}}); err != nil {
		t.Fatalf("seed Run() err = %v", err)
	}
	before, err := os.ReadFile(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sync.Run(context.Background(), cfg, sync.Options{FixtureDir: writeGranolaFixture(t, "[]"), Secrets: noSecrets{}})
	if err == nil || !strings.Contains(err.Error(), "none of the 1 notes has a transcript") {
		t.Fatalf("Run() err = %v", err)
	}
	after, err := os.ReadFile(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the failed sync changed the archive")
	}
}
