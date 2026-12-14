package sync_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/gmeet/config"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/sync"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	_ "modernc.org/sqlite"
)

func TestSyncGeminiExportFormats(t *testing.T) {
	t.Parallel()
	const plain = "Notes\nSynthetic notes\nTranscript\nSynthetic transcript"
	const markdown = "\ufeff# Notes\nSynthetic notes\n# Transcript\nSynthetic transcript"
	for _, tt := range []struct {
		name, md, text string
		unsupported    bool
	}{
		{"plain only", "", plain, false},
		{"markdown with byte order mark", markdown, "", false},
		{"plain fallback", "unknown layout", plain, false},
		{"missing notes in plain text", "", "Transcript\nSynthetic transcript", true},
		{"missing notes in markdown", "# Transcript\nSynthetic transcript", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			doc := fixture.DriveFile{
				ID: "synthetic-doc", Name: "Synthetic meeting - Notes by Gemini",
				ModifiedTime: "2026-02-10T11:00:00Z", ParentPath: "Google Meet",
			}
			write := func(name, body string) string {
				t.Helper()
				if body == "" {
					return ""
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				return name
			}
			doc.ExportMarkdownPath = write("body.md", tt.md)
			doc.ExportPlainPath = write("body.txt", tt.text)
			data, err := json.Marshal(fixture.Manifest{Version: 1, DriveFiles: []fixture.DriveFile{doc}})
			if err != nil {
				t.Fatal(err)
			}
			write("manifest.json", string(data))
			cfg := config.Config{DBPath: filepath.Join(t.TempDir(), "gmeetcrawl.db")}
			result, err := sync.Run(context.Background(), cfg, sync.Options{FixtureDir: dir})
			if tt.unsupported {
				if !sync.IsUnsupportedSchema(err) || result.Code != source.OutcomeUnsupportedSchema {
					t.Fatalf("want unsupported_schema, got %q, %v", result.Code, err)
				}
				return
			}
			if err != nil || result.Artifacts != 2 {
				t.Fatalf("want notes and transcript, got %d artifacts, %v", result.Artifacts, err)
			}
		})
	}
}

func TestUnsupportedFixtureFailsClosed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repoRoot := mustRepoRoot(t)
	fixtureDir := filepath.Join(repoRoot, "testdata", "fixtures", "gdrive", "unsupported")
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "gmeetcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{FixtureDir: fixtureDir})
	if !sync.IsUnsupportedSchema(err) {
		t.Fatalf("Run() err = %v, want unsupported schema", err)
	}
	if result.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("Code = %q", result.Code)
	}
	if _, err := os.Stat(cfg.DBPath); err == nil {
		t.Fatalf("archive created on unsupported schema")
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat(db) = %v", err)
	}
}

func TestSyncCustomFolderRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	fixtureDir := filepath.Join(root, "custom")
	if err := os.MkdirAll(filepath.Join(fixtureDir, "exports"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "version": 1,
  "drive_files": [{
    "id": "gdrive-custom-001",
    "name": "Synthetic archive - Notes by Gemini",
    "modifiedTime": "2026-02-10T11:00:00Z",
    "revisionId": "rev-custom-001",
    "parentPath": "Synthetic Archive",
    "exportMarkdownPath": "exports/custom.md"
  }],
  "calendar_events": []
}`
	exportMD := `# **Notes by Gemini**

### Summary
Custom folder blorp.`
	if err := os.WriteFile(filepath.Join(fixtureDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixtureDir, "exports", "custom.md"), []byte(exportMD), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Version:         1,
		DBPath:          filepath.Join(root, "gmeetcrawl.db"),
		CacheDir:        filepath.Join(root, "cache"),
		LogDir:          filepath.Join(root, "logs"),
		MeetFolderRoots: []string{"Synthetic Archive"},
	}
	result, err := sync.Run(context.Background(), cfg, sync.Options{
		FixtureDir:     fixtureDir,
		CrawlerVersion: "gmeetcrawl-test",
	})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if result.Artifacts != 1 {
		t.Fatalf("Artifacts = %d, want 1", result.Artifacts)
	}
}

func TestSyncSupportedFixture(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repoRoot := mustRepoRoot(t)
	fixtureDir := filepath.Join(repoRoot, "testdata", "fixtures", "gdrive", "supported")
	cfg := config.Config{
		Version:  1,
		DBPath:   filepath.Join(root, "gmeetcrawl.db"),
		CacheDir: filepath.Join(root, "cache"),
		LogDir:   filepath.Join(root, "logs"),
	}
	before := dirSHA256(t, fixtureDir)
	result, err := sync.Run(context.Background(), cfg, sync.Options{
		FixtureDir:     fixtureDir,
		CrawlerVersion: "gmeetcrawl-test",
	})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if result.Code != source.OutcomeOK {
		t.Fatalf("Code = %q", result.Code)
	}
	if result.Artifacts != 3 {
		t.Fatalf("Artifacts = %d, want 3", result.Artifacts)
	}
	after := dirSHA256(t, fixtureDir)
	if before != after {
		t.Fatal("fixture dir hash changed after sync")
	}
	assertOriginal(t, cfg.DBPath, "gdrive-combined-001", "text/markdown", filepath.Join(fixtureDir, "exports", "combined.md"))
}

func assertOriginal(t *testing.T, dbPath, sourceID, contentType, sourcePath string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var gotType string
	var gotBytes []byte
	if err := db.QueryRow(`select content_type, content from originals where source_id = ? order by source_revision desc limit 1`, sourceID).Scan(&gotType, &gotBytes); err != nil {
		t.Fatal(err)
	}
	wantBytes, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if gotType != contentType || string(gotBytes) != string(wantBytes) {
		t.Fatalf("original = (%q, %q), want (%q, %q)", gotType, gotBytes, contentType, wantBytes)
	}
}

func mustRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := wd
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

func dirSHA256(t *testing.T, dir string) string {
	t.Helper()
	var paths []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		paths = append(paths, path)
		return nil
	})
	sort.Strings(paths)
	var parts []byte
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, data...)
	}
	return source.ContentHash(string(parts))
}
