package sync_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/source"
	"github.com/TheAngryPit/meetcrawl/internal/whisp/config"
	"github.com/TheAngryPit/meetcrawl/internal/whisp/sync"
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

func TestUnsupportedSchemaFailsClosed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	sourceDB := filepath.Join(root, "unsupported", "transcriptions.db")
	copyOpenWhisprFixture(t, "unsupported", sourceDB)
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "whispcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{SourceDB: sourceDB})
	if !sync.IsUnsupportedSchema(err) {
		t.Fatalf("Run() err = %v, want unsupported schema", err)
	}
	if result.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("Code = %q, want unsupported_schema", result.Code)
	}
	outcome := source.SyncOutcome{Code: result.Code, Detail: result.Detail}
	if err := outcome.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	if _, err := os.Stat(cfg.DBPath); err == nil {
		t.Fatalf("archive db created on unsupported schema: %s", cfg.DBPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat(archive) = %v", err)
	}
}

func TestSyncIOSSupportedFixture(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	sourceDB := filepath.Join(root, "source", "transcriptions.db")
	copyOpenWhisprFixture(t, "ios-supported", sourceDB)
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "whispcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{SourceDB: sourceDB, CrawlerVersion: "whispcrawl-test"})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if result.Artifacts != 3 {
		t.Fatalf("Artifacts = %d, want 3 (deleted meeting row skipped)", result.Artifacts)
	}
}

func TestSyncSupportedFixture(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	sourceDB := filepath.Join(root, "source", "transcriptions.db")
	copyOpenWhisprFixture(t, "supported", sourceDB)
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "whispcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	before := fileSHA256(t, sourceDB)
	result, err := sync.Run(context.Background(), cfg, sync.Options{SourceDB: sourceDB, CrawlerVersion: "whispcrawl-test"})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if result.Code != source.OutcomeOK {
		t.Fatalf("Code = %q", result.Code)
	}
	if result.Artifacts != 3 {
		t.Fatalf("Artifacts = %d, want 3 (transcript, notes, summary)", result.Artifacts)
	}
	after := fileSHA256(t, sourceDB)
	if before != after {
		t.Fatal("source db hash changed after sync")
	}
}

func TestSyncPreservesOriginalTextAndSafeSegments(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	sourceDB := filepath.Join(root, "source", "transcriptions.db")
	copyOpenWhisprFixture(t, "supported", sourceDB)
	source, err := sql.Open("sqlite", sourceDB)
	if err != nil {
		t.Fatal(err)
	}
	transcript := `[{"text":"Hello.","source":"mic","speaker":"speaker_0","speakerName":"Synthetic Speaker","timestamp":0,"suggestedProfileId":7}]`
	if _, err := source.Exec(`update notes set transcript = ?, content = ?, enhanced_content = ?, updated_at = '' where id = 1`, transcript, "Synthetic notes body.", "Synthetic summary."); err != nil {
		t.Fatal(err)
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "whispcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	if _, err := sync.Run(context.Background(), cfg, sync.Options{SourceDB: sourceDB, CrawlerVersion: "whispcrawl-test"}); err != nil {
		t.Fatalf("Run() = %v", err)
	}

	archive, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	rows, err := archive.Query(`select source_id, content_type, content from originals order by source_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := map[string]struct{ contentType, content string }{
		"1:notes":      {"text/plain", "Synthetic notes body."},
		"1:summary":    {"text/plain", "Synthetic summary."},
		"1:transcript": {"application/json", `[{"text":"Hello.","source":"mic","speaker":"speaker_0","speakerName":"Synthetic Speaker","recorderName":"","timestamp":0,"recordingStartTimestamp":null}]`},
	}
	for rows.Next() {
		var sourceID, contentType string
		var content []byte
		if err := rows.Scan(&sourceID, &contentType, &content); err != nil {
			t.Fatal(err)
		}
		expected, ok := want[sourceID]
		if !ok {
			t.Errorf("unexpected original source id %q", sourceID)
			continue
		}
		if contentType != expected.contentType || string(content) != expected.content {
			t.Errorf("original %q = (%q, %q), want (%q, %q)", sourceID, contentType, content, expected.contentType, expected.content)
		}
		delete(want, sourceID)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(want) != 0 {
		t.Fatalf("missing originals: %v", want)
	}
	var normalized string
	if err := archive.QueryRow(`select normalized_text from artifacts where source_id = '1:transcript'`).Scan(&normalized); err != nil {
		t.Fatal(err)
	}
	if normalized != "[00:00] Synthetic Speaker: Hello." {
		t.Fatalf("normalized transcript = %q", normalized)
	}
}

func fileSHA256(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) = %v", path, err)
	}
	sum := source.ContentHash(string(data))
	return sum
}

func TestSyncLeavesNoCopyOfTheSourceDatabase(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "whispcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	supported := filepath.Join(root, "supported", "transcriptions.db")
	copyOpenWhisprFixture(t, "supported", supported)
	db, err := sql.Open("sqlite", supported)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`create table note_speaker_embeddings (id integer primary key, embedding blob);
insert into note_speaker_embeddings (embedding) values (x'0102030405');`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	unsupported := filepath.Join(root, "unsupported", "transcriptions.db")
	copyOpenWhisprFixture(t, "unsupported", unsupported)

	for name, sourceDB := range map[string]string{"supported": supported, "unsupported": unsupported} {
		_, _ = sync.Run(context.Background(), cfg, sync.Options{SourceDB: sourceDB, CrawlerVersion: "whispcrawl-test"})
		err := filepath.WalkDir(cfg.CacheDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() {
				t.Errorf("%s sync left a file in the cache: %s", name, path)
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
}
