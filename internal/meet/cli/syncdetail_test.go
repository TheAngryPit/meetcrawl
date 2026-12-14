package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/recovery"

	"github.com/TheAngryPit/meetcrawl/internal/meet/cli"
)

var untranscribed = []struct {
	source, list, idKey, noun, empty string
	secondID                         any
}{
	{"granola", "notes", "id", "notes", `[]`, "not_synthetic00002"},
	{"fathom", "meetings", "recording_id", "meetings", `{"transcript":[]}`, 987654322},
	{"fireflies", "transcripts", "id", "meetings", `[]`, "synthetic-fireflies-002"},
	{"grain", "recordings", "id", "recordings", `[]`, "synthetic-grain-002"},
	{"krisp", "meetings", "id", "meetings", `{"segments":[]}`, "019a4988d3f4755ea05e0ad1c5a1eaeb"},
	{"circleback", "meetings", "id", "meetings", `[]`, "WRweb12iCBimU6Vo8cD7y"},
	{"tldv", "meetings", "id", "meetings", `{"data":[]}`, "653663ac7c8dbd00130f11da"},
	{"pocket", "meetings", "id", "meetings", `[]`, "rec_pocket_fixture_standup_002"},
}

func fixtureWith(t *testing.T, source, list, idKey, empty string, secondID any, keepSpoken bool) string {
	t.Helper()
	dir := t.TempDir()
	from := filepath.Join("..", "..", "..", "testdata", "fixtures", source, "supported")
	if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	entries := manifest[list].([]any)
	silent := map[string]any{}
	for key, value := range entries[0].(map[string]any) {
		silent[key] = value
	}
	silent[idKey] = secondID
	silent["transcript_path"] = "transcripts/silent.json"
	if keepSpoken {
		manifest[list] = []any{entries[0], silent}
	} else {
		manifest[list] = []any{silent}
	}
	out, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "transcripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "transcripts", "silent.json"), []byte(empty), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSyncSkipsAMeetingWithoutATranscript(t *testing.T) {
	for _, c := range untranscribed {
		t.Run(c.source, func(t *testing.T) {
			syncAllHome(t)
			var out bytes.Buffer
			app := cli.App{Stdout: &out, Stderr: &bytes.Buffer{}}
			sync := func(keepSpoken bool) error {
				out.Reset()
				dir := fixtureWith(t, c.source, c.list, c.idKey, c.empty, c.secondID, keepSpoken)
				return app.Run(context.Background(), []string{"sync", "--source", c.source, "--fixture", dir})
			}
			if err := sync(true); err != nil {
				t.Fatalf("sync: %v", err)
			}
			want := "detail: skipped 1 " + c.noun + " without a transcript"
			if !strings.Contains(out.String(), want) {
				t.Fatalf("output lacks %q:\n%s", want, out.String())
			}
			out.Reset()
			if err := app.Run(t.Context(), []string{"--json", "status", "--coverage"}); err != nil {
				t.Fatal(err)
			}
			var report struct {
				Result recovery.Coverage `json:"result"`
			}
			if err := json.Unmarshal(out.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, p := range report.Result.Providers {
				if p.Source == c.source && p.Local != nil {
					counts := p.Local.LastSync
					found = counts != nil && counts.Listed == 2 && counts.Captured == 1 && counts.NoTranscript == 1
				}
			}
			if !found {
				t.Fatalf("missing capture counts for %s: %s", c.source, out.String())
			}
			err := sync(false)
			none := "none of the 1 " + c.noun + " has a transcript"
			if err == nil || !strings.Contains(err.Error(), none) {
				t.Fatalf("sync with no transcript at all = %v, want %q", err, none)
			}
		})
	}
}
