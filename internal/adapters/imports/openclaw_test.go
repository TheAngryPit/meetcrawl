package imports

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openClawFixture(t *testing.T) (string, string, map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	session := filepath.Join(root, "2026-01-02", "meeting-1")
	if err := os.MkdirAll(session, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"metadata.json":    []byte(`{"sessionId":"synthetic-id","startedAt":"2026-01-02T03:04:05Z","title":"Synthetic meeting","source":{"providerId":"google-meet"}}` + "\n"),
		"transcript.jsonl": []byte("{\"text\":\"Synthetic words\",\"speaker\":{\"label\":\"Speaker A\"}}\n{\"text\":\"Another line\"}\n"),
		"summary.json":     []byte(`{"sessionId":"synthetic-id","title":"Synthetic meeting","generatedAt":"2026-01-02T03:05:00Z","overview":"Synthetic notes","transcript":[],"decisions":[],"actionItems":[],"risks":[],"utteranceCount":2}` + "\n"),
		"summary.md":       []byte("# Synthetic notes\n\nNo actual meeting.\n"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(session, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root, session, files
}

func TestOpenClawReadsAndPreservesExport(t *testing.T) {
	rootPath, _, expected := openClawFixture(t)
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	records, err := readOpenClaw(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].title != "Synthetic meeting" || !records[0].transcript || !strings.Contains(records[0].text, "Speaker A: Synthetic words") || !strings.Contains(records[0].text, "Synthetic notes") {
		t.Fatalf("unexpected result %#v", records)
	}
	var bundle struct {
		Format string            `json:"format"`
		Files  map[string][]byte `json:"files"`
	}
	if err := json.Unmarshal(records[0].raw, &bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.Format != "openclaw-meetings-export-v1" || len(bundle.Files) != len(expected) {
		t.Fatalf("unexpected bundle %#v", bundle)
	}
	for name, contents := range expected {
		if string(bundle.Files[name]) != string(contents) {
			t.Fatalf("original %s changed", name)
		}
		got, err := os.ReadFile(filepath.Join(rootPath, "2026-01-02", "meeting-1", name))
		if err != nil || string(got) != string(contents) {
			t.Fatalf("source %s changed: %v", name, err)
		}
	}
}

func TestOpenClawRejectsPartialOrInvalidExports(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, string, string)
	}{
		{"missing transcript", func(t *testing.T, root, session string) {
			if err := os.Remove(filepath.Join(session, "transcript.jsonl")); err != nil {
				t.Fatal(err)
			}
		}},
		{"unpaired summary", func(t *testing.T, root, session string) {
			if err := os.Remove(filepath.Join(session, "summary.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"malformed transcript", func(t *testing.T, root, session string) {
			if err := os.WriteFile(filepath.Join(session, "transcript.jsonl"), []byte("{broken}\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"wrong summary identity", func(t *testing.T, root, session string) {
			if err := os.WriteFile(filepath.Join(session, "summary.json"), []byte(`{"sessionId":"other"}`), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"symlink", func(t *testing.T, root, session string) {
			p := filepath.Join(session, "transcript.jsonl")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(session, "summary.md"), p); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rootPath, session, _ := openClawFixture(t)
			tc.change(t, rootPath, session)
			root, err := os.OpenRoot(rootPath)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if result, err := readOpenClaw(context.Background(), root); err == nil {
				t.Fatalf("accepted invalid export: %#v", result)
			}
		})
	}
}

func TestOpenClawAllowsNoSummary(t *testing.T) {
	rootPath, session, _ := openClawFixture(t)
	for _, n := range []string{"summary.json", "summary.md"} {
		if err := os.Remove(filepath.Join(session, n)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if result, err := readOpenClaw(context.Background(), root); err != nil || len(result) != 1 {
		t.Fatalf("result %v error %v", result, err)
	}
}

func TestOpenClawSummaryWithEmptyTranscript(t *testing.T) {
	rootPath, session, _ := openClawFixture(t)
	if err := os.WriteFile(filepath.Join(session, "transcript.jsonl"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	records, err := readOpenClaw(context.Background(), root)
	if err != nil || len(records) != 1 || records[0].transcript || !strings.Contains(records[0].text, "Synthetic notes") {
		t.Fatalf("result %v error %v", records, err)
	}
	if err := os.WriteFile(filepath.Join(session, "summary.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOpenClaw(context.Background(), root); err == nil {
		t.Fatal("accepted session without visible text")
	}
}

func TestOpenClawCountsSilentSessions(t *testing.T) {
	dir, session, _ := openClawFixture(t)
	silent := filepath.Join(filepath.Dir(session), "silent")
	if err := os.Mkdir(silent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(silent, "metadata.json"), []byte(`{"sessionId":"silent","startedAt":"2026-01-02T03:04:05Z","source":{"providerId":"google-meet"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(silent, "transcript.jsonl"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	a := Adapter{Provider: "openclaw", SourceDir: dir, DBPath: filepath.Join(t.TempDir(), "archive.db"), CrawlerVersion: "test"}
	out, err := a.Sync(t.Context())
	if err != nil || out.Capture == nil || out.Capture.Listed != 2 || out.Capture.Captured != 1 || out.Capture.NoTranscript != 1 {
		t.Fatalf("capture %v, error %v", out.Capture, err)
	}
	if err := os.Rename(session, filepath.Join(t.TempDir(), "removed")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Sync(t.Context()); err == nil {
		t.Fatal("accepted a silent-only export")
	}
}
