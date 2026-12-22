package secret

import (
	"bytes"
	"github.com/zalando/go-keyring"
	"io"
	"net/http"
	"os"
	"strings"
)

func init() {
	keyring.MockInit()
	for _, key := range []string{"krisp-api-key", "fireflies-api-key"} {
		if keyring.Set("meetcrawl", key, "synthetic-token") != nil {
			panic("key")
		}
	}
	http.DefaultTransport = fixtureTransport{}
}

type fixtureTransport struct{}

func (fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.Header.Get("Authorization") != "Bearer synthetic-token" {
		panic("unexpected request")
	}
	mode := os.Getenv("PAGINATION_SCENARIO")
	body := "{}"
	status := 200
	switch r.URL.Host {
	case "meeting-api.krisp.ai":
		if r.URL.Path == "/v1/meetings" {
			cursor := r.URL.Query().Get("cursor")
			if cursor == "" {
				body = `{"meetings":[{"id":"one","title":"Synthetic","started_at":"2025-01-01T00:00:00Z","duration":10}],"next_cursor":"private-cursor-marker"}`
			} else if mode == "http" {
				status = 503
			} else if mode == "repeat" {
				body = `{"meetings":[],"next_cursor":"private-cursor-marker"}`
			} else if mode == "missing" {
				body = `{}`
			} else {
				body = `{"meetings":[{"id":"two","title":"Synthetic","started_at":"2025-01-01T00:00:00Z","duration":10}],"next_cursor":null}`
			}
		} else if strings.HasPrefix(r.URL.Path, "/v1/meetings/") {
			body = `{"transcript":{"speakers":{"1":{"first_name":"Synthetic"}},"segments":[{"speaker":1,"text":"Synthetic transcript","start":0,"end":2}]}}`
		} else {
			panic("unexpected path")
		}
	case "api.fireflies.ai":
		if mode != "graphql" {
			panic("unexpected graphql")
		}
		body = `{"errors":[{"message":"private-cursor-marker synthetic-token"}]}`
	default:
		panic("unexpected host")
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(body)), Request: r}, nil
}
