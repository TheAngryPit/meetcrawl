package api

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
	if err := keyring.Set("meetcrawl", "granola-api-key", "synthetic-key"); err != nil {
		panic(err)
	}
	http.DefaultTransport = offlineTransport{}
}

type offlineTransport struct{}

func (offlineTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "public-api.granola.ai" || r.Header.Get("Authorization") != "Bearer synthetic-key" {
		panic("unexpected request")
	}
	mode := os.Getenv("GRANOLA_SCENARIO")
	body := `{"notes":[{"id":"not_12345678901234","title":"synthetic","created_at":"2024-01-01T00:00:00Z","updated_at":"2024-01-01T00:00:00Z"}],"hasMore":false}`
	if strings.HasSuffix(r.URL.Path, "/transcript") {
		body = `{"transcript":[{"text":"synthetic","start_time":"2024-01-01T00:00:00Z","end_time":"2024-01-01T00:00:01Z","speaker":{"source":"microphone"}}],"hasMore":false}`
		if mode == "transcript-array" {
			body = `{"hasMore":false}`
		}
		if mode == "transcript-repeat" || mode == "positive" || mode == "http" {
			if r.URL.Query().Get("cursor") == "" || mode == "transcript-repeat" {
				body = strings.Replace(body, `"hasMore":false`, `"hasMore":true,"cursor":"private-cursor-marker"`, 1)
			}
		}
		if mode == "transcript-missing" {
			body = strings.Replace(body, `"hasMore":false`, `"hasMore":true`, 1)
		}
	}
	if r.URL.Path == "/v1/notes/not_12345678901234" {
		body = `{"id":"not_12345678901234","created_at":"2024-01-01T00:00:00Z","updated_at":"2024-01-01T00:00:00Z"}`
	}
	if r.URL.Path == "/v1/notes" && mode == "list-array" {
		body = `{"hasMore":false}`
	}
	if r.URL.Path == "/v1/notes" && (mode == "list-repeat" || mode == "positive" || mode == "http") {
		if r.URL.Query().Get("cursor") == "" || mode == "list-repeat" {
			body = strings.Replace(body, `"hasMore":false`, `"hasMore":true,"cursor":"private-cursor-marker"`, 1)
		} else {
			body = `{"notes":[],"hasMore":false}`
		}
	}
	if r.URL.Path == "/v1/notes" && mode == "list-missing" {
		body = strings.Replace(body, `"hasMore":false`, `"hasMore":true`, 1)
	}
	if mode == "list-state" && r.URL.Path == "/v1/notes" || mode == "transcript-state" && strings.HasSuffix(r.URL.Path, "/transcript") {
		body = strings.Replace(body, `,"hasMore":false`, "", 1)
	}
	code := 200
	if r.URL.Query().Get("cursor") != "" && mode == "http" {
		code = 503
	}
	if r.URL.Query().Get("cursor") != "" && mode == "positive" && strings.HasSuffix(r.URL.Path, "/transcript") {
		body = strings.Replace(body, "synthetic", "secondpage", 1)
	}
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(body)), Request: r}, nil
}
