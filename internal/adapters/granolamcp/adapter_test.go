package granolamcp

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	reader "github.com/TheAngryPit/meetcrawl/internal/granolamcp"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func TestCaptureRetainsOriginalsAndRejectsPartial(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "archive.db")
	base := []reader.Meeting{
		{ID: "mcp:one", Title: "Synthetic title", Summary: "Synthetic summary", Transcript: "Synthetic transcript", Start: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)},
		{ID: "mcp:two", Summary: "Second summary"},
	}
	got := base
	a := Adapter{DBPath: path, read: func(context.Context) ([]reader.Meeting, error) { return got, nil }}
	out, err := a.Sync(ctx)
	if err != nil || out.Code != source.OutcomeOK || out.Capture.Captured != 2 || out.Artifacts[0].Privacy != source.PrivacyPrivate || out.Artifacts[0].Fidelity != source.FidelityTranscript || out.Artifacts[1].Fidelity != source.FidelitySummary {
		t.Fatalf("outcome %#v error %v", out, err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var text, original string
	if err := db.QueryRow("select normalized_text from artifacts where source_id = ?", "mcp:one").Scan(&text); err != nil || !strings.Contains(text, "Synthetic transcript") {
		t.Fatal(text, err)
	}
	if err := db.QueryRow("select cast(content as text) from originals where source_id = ?", "mcp:one").Scan(&original); err != nil || !strings.Contains(original, "Synthetic transcript") {
		t.Fatal(original, err)
	}
	assertCount := func(table string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow("select count(*) from " + table).Scan(&n); err != nil || n != want {
			t.Fatalf("%s count %d want %d err %v", table, n, want, err)
		}
	}
	assertCount("sync_runs", 1)
	got = []reader.Meeting{{ID: "mcp:one", Summary: "New summary", Pending: true}, {ID: "mcp:three", Transcript: "Fresh"}}
	out, err = a.Sync(ctx)
	if err == nil || out.Code != source.OutcomeFailed {
		t.Fatal(out, err)
	}
	assertCount("sync_runs", 1)
	assertCount("artifacts", 2)
	assertCount("originals", 2)
	got = []reader.Meeting{{ID: "mcp:one", Summary: "Summary without prior transcript"}, {ID: "mcp:three", Transcript: "Fresh"}}
	if _, err = a.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	var after string
	if err := db.QueryRow("select normalized_text from artifacts where source_id = ?", "mcp:one").Scan(&after); err != nil || after != text {
		t.Fatal(after, err)
	}
	assertCount("artifacts", 3)
	got = []reader.Meeting{{ID: "mcp:one", Transcript: "Revised synthetic transcript"}}
	if _, err = a.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	assertCount("artifact_revisions", 1)
	assertCount("originals", 4)
}

func TestReaderErrorsAreReportedWithoutPayload(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code source.OutcomeCode
	}{
		{reader.ErrIncomplete, source.OutcomeUnsupportedSchema},
		{reader.ErrUnavailable, source.OutcomeFailed},
	} {
		a := Adapter{read: func(context.Context) ([]reader.Meeting, error) { return nil, tc.err }}
		out, err := a.Sync(t.Context())
		if !errors.Is(err, tc.err) || out.Code != tc.code || out.Detail != tc.err.Error() {
			t.Fatal(out, err)
		}
	}
}

func TestCaptureRejectsFailuresAndMalformed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		meetings []reader.Meeting
		err      error
	}{
		{"reader error", nil, errors.New("private text must not leak")},
		{"empty", nil, nil},
		{"duplicate", []reader.Meeting{{ID: "x", Transcript: "one"}, {ID: "x", Transcript: "two"}}, nil},
		{"invalid id", []reader.Meeting{{ID: "\n", Transcript: "one"}}, nil},
		{"no text", []reader.Meeting{{ID: "one"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), read: func(context.Context) ([]reader.Meeting, error) { return tc.meetings, tc.err }}
			out, err := a.Sync(t.Context())
			if err == nil || out.Code != source.OutcomeFailed || strings.Contains(out.Detail, "private text") {
				t.Fatal(out, err)
			}
		})
	}
}
