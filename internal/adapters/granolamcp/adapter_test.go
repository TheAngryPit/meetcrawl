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

func TestCaptureRetainsOriginalsAndRejectsFailedScans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	got := []reader.Meeting{
		{ID: "mcp:one", Title: "Synthetic title", Summary: "Synthetic summary", Start: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)},
		{ID: "mcp:two", Summary: "Second summary"},
		{ID: "mcp:empty", Summary: ""},
	}
	var failure error
	a := Adapter{DBPath: path, run: func(_ context.Context, persist func([]reader.Meeting) error) error {
		if failure != nil {
			return failure
		}
		return persist(got)
	}}
	out, err := a.Sync(t.Context())
	if err != nil || out.Code != source.OutcomeOK || out.Capture.Captured != 2 || out.Capture.Empty != 1 || out.Artifacts[0].Privacy != source.PrivacyPrivate || out.Artifacts[0].Fidelity != source.FidelitySummary {
		t.Fatalf("outcome %#v error %v", out, err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var text, original string
	if err := db.QueryRow("select normalized_text from artifacts where source_id = ?", "mcp:one").Scan(&text); err != nil || !strings.Contains(text, "Synthetic summary") {
		t.Fatal(text, err)
	}
	if err := db.QueryRow("select cast(content as text) from originals where source_id = ?", "mcp:one").Scan(&original); err != nil || !strings.Contains(original, "Synthetic summary") {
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
	failure = reader.ErrQuota
	out, err = a.Sync(t.Context())
	if !errors.Is(err, reader.ErrQuota) || out.Code != source.OutcomeFailed {
		t.Fatal(out, err)
	}
	assertCount("sync_runs", 1)
	assertCount("artifacts", 2)
	assertCount("originals", 2)
	failure = nil
	got = []reader.Meeting{{ID: "mcp:one", Summary: "Revised synthetic summary"}}
	if _, err = a.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertCount("artifact_revisions", 1)
	assertCount("originals", 3)
	assertCount("artifacts", 2)
}

func TestReaderErrorsAreReportedWithoutPayload(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code source.OutcomeCode
	}{
		{reader.ErrIncomplete, source.OutcomeUnsupportedSchema},
		{reader.ErrUnavailable, source.OutcomeFailed},
		{reader.ErrQuota, source.OutcomeFailed},
		{reader.ErrConfigPath, source.OutcomeFailed},
		{reader.ErrConfigInvalid, source.OutcomeFailed},
		{reader.ErrMissingClient, source.OutcomeFailed},
	} {
		a := Adapter{run: func(context.Context, func([]reader.Meeting) error) error { return tc.err }}
		out, err := a.Sync(t.Context())
		if !errors.Is(err, tc.err) || out.Code != tc.code || out.Detail != tc.err.Error() {
			t.Fatal(out, err)
		}
	}
}

func TestCommittedWarningsPreserveCountsAndRemainSanitized(t *testing.T) {
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), run: func(_ context.Context, persist func([]reader.Meeting) error) error {
		if err := persist([]reader.Meeting{{ID: "mcp:one", Summary: "synthetic"}, {ID: "mcp:empty"}}); err != nil {
			return err
		}
		return &reader.Warnings{Cleanup: true, Unlisted: true}
	}}
	out, err := a.Sync(t.Context())
	if err != nil || out.Code != source.OutcomeOK || out.Capture.Captured != 1 || out.Capture.Empty != 1 ||
		!strings.Contains(out.Detail, reader.ErrCleanup.Error()) || !strings.Contains(out.Detail, reader.ErrUnlisted.Error()) ||
		!strings.Contains(out.Detail, "1") || strings.Contains(out.Detail, "synthetic secret") {
		t.Fatalf("outcome %#v error %v", out, err)
	}
}

func TestWarningsJoinedWithFailureDoNotBecomeSuccess(t *testing.T) {
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), run: func(_ context.Context, persist func([]reader.Meeting) error) error {
		if err := persist([]reader.Meeting{{ID: "mcp:one", Summary: "synthetic"}}); err != nil {
			return err
		}
		return errors.Join(&reader.Warnings{Cleanup: true}, errors.New("synthetic secret"))
	}}
	out, err := a.Sync(t.Context())
	if err == nil || out.Code != source.OutcomeFailed || strings.Contains(out.Detail, "synthetic secret") {
		t.Fatalf("outcome %#v error %v", out, err)
	}
}

func TestQuotaErrorDoesNotExposeWrappedPayload(t *testing.T) {
	a := Adapter{run: func(context.Context, func([]reader.Meeting) error) error {
		return errors.Join(&reader.QuotaError{RetryAfter: 47}, errors.New("synthetic secret"))
	}}
	out, err := a.Sync(t.Context())
	if !errors.Is(err, reader.ErrQuota) || !strings.Contains(out.Detail, "47") || strings.Contains(out.Detail, "synthetic secret") {
		t.Fatalf("outcome %#v error %v", out, err)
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
		{"duplicate", []reader.Meeting{{ID: "x", Summary: "one"}, {ID: "x", Summary: "two"}}, nil},
		{"invalid id", []reader.Meeting{{ID: "\n", Summary: "one"}}, nil},
		{"no text", []reader.Meeting{{ID: "one"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), run: func(_ context.Context, persist func([]reader.Meeting) error) error {
				if tc.err != nil {
					return tc.err
				}
				return persist(tc.meetings)
			}}
			out, err := a.Sync(t.Context())
			if err == nil || out.Code != source.OutcomeFailed || strings.Contains(out.Detail, "private text") {
				t.Fatal(out, err)
			}
		})
	}
}
