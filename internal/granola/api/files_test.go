package api

import (
	"context"
	"database/sql"
	"path/filepath"

	"fmt"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	_ "modernc.org/sqlite"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFileNoteValidationAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		private    bool
		valid      bool
	}{
		{"valid", `{"id":"not_synthetic00001","summary_text":"synthetic","private_notes_text":"synthetic","summary_markdown":"summary","attachments":[]}`, false, true},
		{"missing private", `{"id":"not_synthetic00001","summary_text":"synthetic","private_notes_text":"synthetic","summary_markdown":"summary","attachments":[]}`, true, false},
		{"missing attachments", `{"id":"not_synthetic00001","summary_text":"synthetic","private_notes_text":"synthetic","summary_markdown":"summary"}`, false, false},
		{"mismatched id", `{"id":"other","summary_text":"synthetic","private_notes_text":"synthetic","summary_markdown":"summary","attachments":[]}`, false, false},
		{"duplicate", `{"id":"not_synthetic00001","summary_text":"synthetic","private_notes_text":"synthetic","summary_markdown":null,"attachments":[{"id":"a","object":"attachment"},{"id":"a","object":"attachment"}]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseFileNote([]byte(tc.body), "not_synthetic00001", tc.private)
			if (err == nil) != tc.valid {
				t.Fatalf("got %v", err)
			}
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/notes/not_synthetic00001" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("unexpected request")
		}
		fmt.Fprint(w, `{"id":"not_synthetic00001","summary_text":"synthetic","private_notes_text":"synthetic","summary_markdown":"synthetic","attachments":[]}`)
	}))
	defer server.Close()
	c := &LiveClient{http: server.Client(), baseURL: server.URL, token: "synthetic"}
	if _, err := c.fileNote(context.Background(), "not_synthetic00001", false); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshAttachmentRequiresCurrentRevision(t *testing.T) {
	const noteID = "not_synthetic00001"
	var stamp = "2026-01-15T14:30:00Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":"%s","updated_at":"%s","summary_text":"s","summary_markdown":"s","attachments":[{"id":"att_synthetic","object":"attachment","type":"photo","width":1,"height":1,"url":"https://storage.googleapis.com/synthetic?secret=synthetic","url_expires_at":"2099-01-01T00:00:00Z"}]}`, noteID, stamp)
	}))
	defer server.Close()
	c := &LiveClient{http: server.Client(), baseURL: server.URL, token: "synthetic"}
	if _, err := c.refreshAttachment(context.Background(), noteID, stamp, "att_synthetic", false); err != nil {
		t.Fatal(err)
	}
	stamp = "2026-01-15T15:00:00Z"
	if _, err := c.refreshAttachment(context.Background(), noteID, "2026-01-15T14:30:00Z", "att_synthetic", false); err == nil {
		t.Fatal("accepted changed note revision")
	}
	if _, err := c.refreshAttachment(context.Background(), noteID, stamp, "missing", false); err == nil {
		t.Fatal("accepted missing attachment")
	}
}

func TestFileListingRejectsChangedDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/notes":
			fmt.Fprint(w, `{"notes":[{"id":"not_synthetic00001","created_at":"2026-01-15T14:00:00Z","updated_at":"2026-01-15T14:30:00Z"}],"hasMore":false,"cursor":null}`)
		case "/v1/notes/not_synthetic00001":
			fmt.Fprint(w, `{"id":"not_synthetic00001","updated_at":"2026-01-15T15:00:00Z","summary_text":"s","summary_markdown":"s","attachments":[]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &LiveClient{http: server.Client(), baseURL: server.URL, token: "synthetic"}
	r, err := material.Run(context.Background(), db, func(sink *material.Capture) error { return c.CaptureFiles(context.Background(), sink, false) })
	if err == nil || !r.ListingFailed || r.Captured != 0 {
		t.Fatalf("accepted changed note %+v %v", r, err)
	}
}
