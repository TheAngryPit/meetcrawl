package api

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/material"
	_ "modernc.org/sqlite"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCaptureRecordingsPartialPagination(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	requests := 0
	c := &LiveClient{baseURL: "https://grain.invalid", token: "fixture", http: &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		var body string
		if r.Method == "POST" {
			body = `{"cursor":"same","recordings":[{"id":"123"},{"id":"123"}]}`
		} else {
			body = "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Header: make(http.Header), Request: r}, nil
	})}}
	result, err := material.Run(context.Background(), db, func(sink *material.Capture) error { return c.CaptureRecordings(context.Background(), sink) })
	if err == nil || !result.ListingFailed || result.Captured != 1 || requests != 3 {
		t.Fatalf("result=%+v requests=%d error=%v", result, requests, err)
	}
}
func TestSafeRecordingID(t *testing.T) {
	for _, id := range []string{"../x", "x?token=bad", "x/y", "x y", ""} {
		if safeRecordingID(id) {
			t.Fatalf("accepted %q", id)
		}
	}
}
