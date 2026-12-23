package zoom

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func fixtures(name string) string {
	return filepath.Join("..", "..", "..", "testdata", "fixtures", "zoom", name)
}

func TestFixtureCaptureAndExport(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "archive.db")
	a := Adapter{DBPath: dbPath, FixtureDir: fixtures("supported")}
	out, err := a.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if out.Code != source.OutcomeOK || out.Capture.Listed != 1 || out.Capture.Captured != 1 || len(out.Artifacts) != 1 || !strings.Contains(out.Artifacts[0].NormalizedText, "zoomsynthetic") {
		t.Fatalf("unexpected capture: %+v", out)
	}
	r, err := a.SyncFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Captured != 1 || r.Unsupported != 1 || r.State != "complete" {
		t.Fatalf("unexpected report %+v", r)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cov, err := material.Inspect(ctx, db)
	if err != nil || cov.Captures != 1 || cov.Invalid != 0 {
		t.Fatalf("coverage %+v %v", cov, err)
	}
	var got []byte
	err = material.Each(ctx, db, func(_ material.File, r io.Reader) error { got, err = io.ReadAll(r); return err })
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte("\x00\x00\x00\x18ftypisomsynthetic")) {
		t.Fatal("recording mismatch")
	}
}

func TestRejectUnknownFixtureAndMissingRange(t *testing.T) {
	dir := t.TempDir()
	a := Adapter{DBPath: filepath.Join(dir, "a.db"), FixtureDir: fixtures("unsupported")}
	out, err := a.Sync(context.Background())
	if err == nil || out.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("got %+v %v", out, err)
	}
	a.FixtureDir = ""
	if _, err = a.Sync(context.Background()); err == nil {
		t.Fatal("expected explicit date range")
	}
	for _, dates := range [][2]string{{"2026-01-31", "2026-03-02"}, {"2026-01-01", "2026-02-02"}} {
		a.From, a.To = dates[0], dates[1]
		if a.validate() == nil {
			t.Fatalf("range accepted %v", dates)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeSecret struct{}

func (fakeSecret) Resolve(context.Context, string) (string, error) { return "synthetic-token", nil }

func response(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r, ContentLength: int64(len(body))}
}

func TestListPaginationAndDownload(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join(fixtures("supported"), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err = json.Unmarshal(manifest, &f); err != nil {
		t.Fatal(err)
	}
	transcript, err := os.ReadFile(filepath.Join(fixtures("supported"), "transcript.vtt"))
	if err != nil {
		t.Fatal(err)
	}
	f.Meetings[0].Files = f.Meetings[0].Files[:1]
	f.Meetings[0].Files[0].DownloadURL = "https://zoom.us/rec/download/1"
	calls := 0
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "Bearer synthetic-token" {
			t.Errorf("missing token for %s", req.URL.Host)
		}
		if req.URL.Host == "api.zoom.us" {
			calls++
			if req.URL.Query().Get("recording_source_type") != "cloud_recording_only" {
				t.Error("expected cloud recordings only")
			}
			if req.URL.Query().Get("from") != "2026-01-01" || req.URL.Query().Get("to") != "2026-01-30" {
				t.Error("incorrect range")
			}
			if calls == 1 {
				b, _ := json.Marshal(map[string]any{"meetings": f.Meetings, "total_records": 2, "next_page_token": "page2"})
				return response(req, 200, string(b)), nil
			}
			if req.URL.Query().Get("next_page_token") != "page2" {
				t.Error("missing cursor")
			}
			second := f.Meetings[0]
			second.UUID = "synthetic-other"
			second.Files = []recording{}
			b, _ := json.Marshal(map[string]any{"meetings": []meeting{second}, "total_records": 2, "next_page_token": ""})
			return response(req, 200, string(b)), nil
		}
		return response(req, 200, string(transcript)), nil
	})}
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "a.db"), From: "2026-01-01", To: "2026-01-30", TokenRef: "token", Secrets: fakeSecret{}, client: client}
	out, err := a.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || out.Capture.Listed != 2 || out.Capture.Captured != 1 || out.Capture.NoTranscript != 1 {
		t.Fatalf("unexpected counts %+v calls %d", out.Capture, calls)
	}
}

func TestRedirectProtectsBearerAndRejectsUnsafeTargets(t *testing.T) {
	var received []string
	a := Adapter{client: &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		received = append(received, req.Header.Get("Authorization"))
		if req.URL.Host == "zoom.us" {
			r := response(req, 302, "")
			r.Header.Set("Location", "https://signed.cloudfront.net/object")
			return r, nil
		}
		return response(req, 200, "ok"), nil
	})}}
	res, err := a.download(context.Background(), "synthetic-token", "https://zoom.us/rec/download/x")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(received) != 2 || received[0] != "Bearer synthetic-token" || received[1] != "" {
		t.Fatalf("bearer sent to unexpected host: %v", received)
	}
	for _, target := range []string{"http://zoom.us/file", "https://evilzoom.us/file", "https://127.0.0.1/file", "https://zoom.us.evil.test/file", "https://user@zoom.us/file"} {
		if _, err = a.download(context.Background(), "synthetic-token", target); err == nil {
			t.Fatalf("accepted %s", target)
		}
	}
}

func TestIncompletePaginationDoesNotWriteArchive(t *testing.T) {
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "a.db"), From: "2026-01-01", To: "2026-01-30", TokenRef: "token", Secrets: fakeSecret{}, client: &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		return response(req, 200, `{"meetings":[],"total_records":1}`), nil
	})}}
	if _, err := a.Sync(context.Background()); err == nil {
		t.Fatal("incomplete listing accepted")
	}
	if _, err := os.Stat(a.DBPath); !os.IsNotExist(err) {
		t.Fatalf("archive changed on incomplete listing: %v", err)
	}
}

func TestUnlistedRecordingCountIsRejected(t *testing.T) {
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "a.db"), From: "2026-01-01", To: "2026-01-30", TokenRef: "token", Secrets: fakeSecret{}, client: &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		return response(req, 200, `{"meetings":[{"uuid":"id1","start_time":"2026-01-01T10:00:00Z","recording_count":2,"recording_files":[]}],"total_records":1}`), nil
	})}}
	if _, err := a.Sync(context.Background()); err == nil {
		t.Fatal("incomplete recording listing accepted")
	}
	if _, err := os.Stat(a.DBPath); !os.IsNotExist(err) {
		t.Fatalf("archive changed after incomplete listing: %v", err)
	}
}
