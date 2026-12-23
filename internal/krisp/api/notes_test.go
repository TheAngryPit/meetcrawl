package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNotesResponse(t *testing.T) {
	for _, tc := range []struct {
		name, body           string
		invalid, unavailable bool
	}{
		{"nested", `{"id":"synthetic","notes":{"blocks":[{"type":"heading","children":[{"text":"synthetic"}]}],"extra":"kept"}}`, false, false},
		{"unavailable", `{"id":"synthetic","notes":null}`, false, true},
		{"wrong identity", `{"id":"wrong","notes":{"blocks":[]}}`, true, false},
		{"missing notes", `{"id":"synthetic"}`, true, false},
		{"missing blocks", `{"id":"synthetic","notes":{}}`, true, false},
		{"null blocks", `{"id":"synthetic","notes":{"blocks":null}}`, true, false},
		{"invalid block", `{"id":"synthetic","notes":{"blocks":[null]}}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notes, err := parseNotes(json.RawMessage(tc.body), "synthetic")
			if errors.Is(err, ErrNotesSchema) != tc.invalid || (len(notes) == 0) != (tc.invalid || tc.unavailable) {
				t.Fatalf("notes=%s err=%v", notes, err)
			}
			if tc.name == "nested" && string(notes) != `{"blocks":[{"type":"heading","children":[{"text":"synthetic"}]}],"extra":"kept"}` {
				t.Fatalf("unknown fields lost: %s", notes)
			}
		})
	}
}

func TestNotesRequestAndRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/meetings/synthetic" || r.URL.Query().Get("fields") != "notes" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("invalid request")
		}
		fmt.Fprint(w, `{"id":"synthetic","notes":{"blocks":[]}}`)
	}))
	defer server.Close()
	client := &LiveClient{http: server.Client(), baseURL: server.URL, token: "synthetic"}
	if _, err := client.Notes(context.Background(), "synthetic"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Notes(context.Background(), "../bad"); !errors.Is(err, ErrNotesSchema) {
		t.Fatalf("unsafe id accepted: %v", err)
	}
}
