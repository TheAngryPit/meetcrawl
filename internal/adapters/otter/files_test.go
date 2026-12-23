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
)

func TestAudioFixtureCaptureAndMissing(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("page-1.json", []byte(`{"meta":{"has_more":false},"data":[{"id":"one"},{"id":"two"}]}`))
	write("audio-one.json", []byte(`{"data":{"url":"https://unreachable.invalid/one"}}`))
	write("audio-two.json", []byte(`{"data":{"url":"https://unreachable.invalid/two"}}`))
	write("audio-one.mp3", []byte("ID3\x03synthetic audio"))
	db := filepath.Join(t.TempDir(), "db")
	report, err := (Adapter{DBPath: db, FixtureDir: dir}).SyncFiles(context.Background())
	if err != nil || report.State != "partial" || report.Listed != 2 || report.Captured != 1 || report.Missing != 1 {
		t.Fatalf("report %+v err %v", report, err)
	}
	s, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var content []byte
	if err := s.QueryRow(`select data from file_chunks where ordinal=0`).Scan(&content); err != nil || string(content) != "ID3\x03synthetic audio" {
		t.Fatalf("audio not stored: %q %v", content, err)
	}
}

func TestAudioDeniedMissingInvalidAndNoTokenOnMedia(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.otter.ai" || req.Header.Get("Authorization") != "Bearer synthetic" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		status, body := 200, ""
		switch req.URL.Path {
		case "/v1/conversations":
			body = `{"meta":{"has_more":false},"data":[{"id":"one"},{"id":"two"},{"id":"three"},{"id":"four"}]}`
		case "/v1/conversations/one/audio":
			status = 403
		case "/v1/conversations/two/audio":
			status = 404
		case "/v1/conversations/three/audio":
			body = `{}`
		case "/v1/conversations/four/audio":
			body = `{"data":{"url":"http://127.0.0.1:1/media"}}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
	})}
	report, err := (Adapter{DBPath: filepath.Join(t.TempDir(), "db"), TokenRef: "ref", Secrets: credential("synthetic"), HTTPClient: client}).SyncFiles(context.Background())
	if err == nil || report.Listed != 4 || report.DownloadDenied != 1 || report.Missing != 1 || report.Invalid != 1 || report.Failed != 1 {
		t.Fatalf("report %+v err %v", report, err)
	}
}
