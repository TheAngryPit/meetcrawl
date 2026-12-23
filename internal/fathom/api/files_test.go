package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func TestDownloadUsesPrivatePollingWithoutDestination(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Api-Key") != "synthetic-key" {
			t.Error("missing key")
		}
		switch calls {
		case 1:
			if r.Method != "POST" || r.URL.Path != "/recordings/42/download" {
				t.Errorf("request %s %s", r.Method, r.URL.Path)
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "{}" {
				t.Errorf("request body %q", body)
			}
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"download_id":"dl_fixture","recording_id":42,"status":"processing"}`)
		case 2:
			if r.Method != "GET" || r.URL.Path != "/recordings/42/downloads/dl_fixture" {
				t.Errorf("poll %s %s", r.Method, r.URL.Path)
			}
			fmt.Fprint(w, `{"download_id":"dl_fixture","recording_id":42,"status":"completed","video":{"url":"https://media.fathom.ai/fixture","content_type":"video/mp4","file_size_bytes":15,"expires_at":"2099-01-01T00:00:00Z"}}`)
		default:
			t.Errorf("extra request %d", calls)
		}
	}))
	defer server.Close()
	c := &LiveClient{http: server.Client(), baseURL: server.URL, token: "synthetic-key"}
	status, reason := c.download(context.Background(), 42)
	if reason != "" || calls != 2 || status.Video == nil {
		t.Fatalf("status=%+v reason=%s calls=%d", status, reason, calls)
	}
	file, asset, reason := selectFile(status)
	if reason != "" || asset != "video" || file.Size != 15 {
		t.Fatalf("file=%+v asset=%s reason=%s", file, asset, reason)
	}
}

func TestDownloadRejectsBadResponses(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		want       material.Reason
	}{
		{"wrong record", `{"download_id":"dl_ok","recording_id":99,"status":"completed"}`, 202, material.Invalid},
		{"invalid id", `{"download_id":"../../secret","recording_id":42,"status":"processing"}`, 202, material.Invalid},
		{"failed", `{"download_id":"dl_ok","recording_id":42,"status":"failed"}`, 202, material.Failed},
		{"no media", "{}", 422, material.Unavailable},
		{"denied", `{}`, 403, material.DownloadDenied},
		{"redirect", `{}`, 302, material.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code); fmt.Fprint(w, tc.body) }))
			defer server.Close()
			c := &LiveClient{http: server.Client(), baseURL: server.URL, token: "synthetic"}
			_, got := c.download(context.Background(), 42)
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

func TestSelectFileRejectsExpiredAndAmbiguous(t *testing.T) {
	valid := &downloadFile{URL: "https://media.fathom.ai/synthetic", Size: 12, ContentType: "video/mp4", Expires: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	_, _, reason := selectFile(downloadStatus{Video: valid, Audio: valid})
	if reason != material.Invalid {
		t.Fatal(reason)
	}
	expired := *valid
	expired.Expires = "2000-01-01T00:00:00Z"
	_, _, reason = selectFile(downloadStatus{Video: &expired})
	if reason != material.Invalid {
		t.Fatal(reason)
	}
	invalid := *valid
	invalid.ContentType = "text/html"
	_, _, reason = selectFile(downloadStatus{Video: &invalid})
	if reason != material.Unsupported {
		t.Fatal(reason)
	}
}

func TestValidDownloadID(t *testing.T) {
	for _, s := range []string{"", "../id", "a/b", "a\n", strings.Repeat("a", 201)} {
		if validDownloadID(s) {
			t.Fatalf("accepted %q", s)
		}
	}
	if !validDownloadID("dl_AZ09-_") {
		t.Fatal("valid id rejected")
	}
}
