package otter

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/source"
	_ "modernc.org/sqlite"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type credential string

func (c credential) Resolve(context.Context, string) (string, error) { return string(c), nil }

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs("../../../testdata/fixtures/otter/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFixtureArchivesOriginalAndSkipsMissingTranscript(t *testing.T) {
	db := filepath.Join(t.TempDir(), "archive.db")
	a := Adapter{DBPath: db, FixtureDir: fixture(t, "supported")}
	out, err := a.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.Code != source.OutcomeOK || out.Capture.Listed != 2 || out.Capture.Captured != 1 || out.Capture.NoTranscript != 1 || out.Artifacts[0].NormalizedText != "ottersynthetic transcript" {
		t.Fatalf("unexpected result: %+v", out)
	}
	s, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var raw []byte
	if err = s.QueryRow("select content from originals where source_id = ?", "synthetic1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if string(raw) != "ottersynthetic transcript" {
		t.Fatal("original response changed")
	}
}

func TestUnsupportedFixtureLeavesArchiveUnchanged(t *testing.T) {
	db := filepath.Join(t.TempDir(), "archive.db")
	_, err := (Adapter{DBPath: db, FixtureDir: fixture(t, "supported")}).Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out, err := (Adapter{DBPath: db, FixtureDir: fixture(t, "unsupported")}).Sync(context.Background())
	if err == nil || out.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("unexpected result %+v %v", out, err)
	}
	s, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var count int
	if err = s.QueryRow("select count(*) from artifacts").Scan(&count); err != nil || count != 1 {
		t.Fatalf("archive count %d %v", count, err)
	}
}

func TestPaginationAuthenticationAndRedirects(t *testing.T) {
	requests := 0
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Host != "api.otter.ai" || req.Header.Get("Authorization") != "Bearer synthetic" {
			t.Errorf("unexpected request %s", req.URL)
		}
		var body string
		switch {
		case req.URL.Path == "/v1/conversations" && req.URL.Query().Get("cursor") == "":
			body = `{"meta":{"has_more":true,"next_cursor":"next"},"data":[{"id":"one"}]}`
		case req.URL.Path == "/v1/conversations" && req.URL.Query().Get("cursor") == "next":
			body = `{"meta":{"has_more":false},"data":[{"id":"two"}]}`
		case req.URL.Path == "/v1/conversations/one":
			body = `{"data":{"id":"one","relationships":{"transcript":{"content":"one synthetic"}}}}`
		case req.URL.Path == "/v1/conversations/two":
			body = `{"data":{"id":"two","relationships":{"transcript":{"content":"two synthetic"}}}}`
		default:
			t.Fatalf("unexpected endpoint %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
	})}
	out, err := (Adapter{DBPath: filepath.Join(t.TempDir(), "db"), TokenRef: "ref", Secrets: credential("synthetic"), HTTPClient: client}).Sync(context.Background())
	if err != nil || requests != 4 || out.Capture.Listed != 2 {
		t.Fatalf("requests %d outcome %+v err %v", requests, out, err)
	}
	client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	out, err = (Adapter{DBPath: filepath.Join(t.TempDir(), "db"), TokenRef: "ref", Secrets: credential("synthetic"), HTTPClient: client}).Sync(context.Background())
	if err == nil || out.Code != source.OutcomeFailed {
		t.Fatal("redirect accepted")
	}
}

func TestRepeatedCursorAndMissingCredentialFailClosed(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		body := `{"meta":{"has_more":true,"next_cursor":"same"},"data":[{"id":"one"}]}`
		if req.URL.Path == "/v1/conversations/one" {
			body = `{"data":{"id":"one","relationships":{"transcript":{"content":"synthetic"}}}}`
		} else if req.URL.Query().Get("cursor") == "same" {
			body = `{"meta":{"has_more":true,"next_cursor":"same"},"data":[{"id":"two"}]}`
		} else if req.URL.Path == "/v1/conversations/two" {
			body = `{"data":{"id":"two","relationships":{"transcript":{"content":"synthetic"}}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
	})}
	db := filepath.Join(t.TempDir(), "db")
	out, err := (Adapter{DBPath: db, TokenRef: "ref", Secrets: credential("synthetic"), HTTPClient: client}).Sync(context.Background())
	if err == nil || out.Code != source.OutcomeFailed {
		t.Fatal("repeated cursor accepted")
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("incomplete scan wrote archive: %v", err)
	}
	calls = 0
	out, err = (Adapter{DBPath: db, Secrets: credential("synthetic"), HTTPClient: client}).Sync(context.Background())
	if err == nil || out.Code != source.OutcomeFailed || calls != 0 {
		t.Fatal("missing token reference accepted")
	}
}

func TestRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		calls := 0
		client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			status := 200
			body := ""
			switch calls {
			case 1:
				status = 429
			case 2:
				if time.Since(start) < 2*time.Second {
					t.Fatal("ignored retry delay")
				}
				body = `{"meta":{"has_more":false},"data":[{"id":"one"}]}`
			case 3:
				if time.Since(start) < 2100*time.Millisecond {
					t.Fatal("requests not paced")
				}
				body = `{"data":{"id":"one","relationships":{"transcript":{"content":"synthetic"}}}}`
			default:
				t.Fatal("unexpected retry")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": []string{"2"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		})}
		a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), TokenRef: "ref", Secrets: credential("synthetic"), HTTPClient: client}
		if _, err := a.Sync(t.Context()); err != nil || calls != 3 {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
		calls = 0
		client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 429, Body: http.NoBody, Request: req}, nil
		})
		if _, err := a.Sync(t.Context()); err == nil || calls != 3 {
			t.Fatalf("unbounded retry: %d %v", calls, err)
		}
	})
}
