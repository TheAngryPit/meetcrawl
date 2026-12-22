package material

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/zalando/go-keyring"
)

func init() {
	keyring.MockInit()
	if err := keyring.Set("meetcrawl", "grain-pat", "synthetic-grain-marker"); err != nil {
		panic(err)
	}
	http.DefaultTransport = backfillTransport{}
}

type backfillTransport struct{}

func (backfillTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "api.grain.com" || req.Header.Get("Authorization") != "Bearer synthetic-grain-marker" {
		panic("unexpected request")
	}
	mode := os.Getenv("BACKFILL_SCENARIO")
	status := 200
	var body string
	switch req.URL.Path {
	case "/_/public-api/v2/recordings":
		if req.Method != "POST" {
			panic("unexpected method")
		}
		body = `{"cursor":null,"recordings":[{"id":"first","title":"Synthetic first","start_datetime":"2026-01-15T14:00:00Z","end_datetime":"2026-01-15T14:30:00Z"},{"id":"second","title":"Synthetic second","start_datetime":"2026-01-16T14:00:00Z","end_datetime":"2026-01-16T14:30:00Z"}]}`
		if mode == "changed" {
			body = strings.Replace(body, "Synthetic first", "Revised first", 1)
		}
	case "/_/public-api/v2/recordings/first/transcript", "/_/public-api/v2/recordings/second/transcript":
		if req.Method != "GET" {
			panic("unexpected method")
		}
		first := strings.Contains(req.URL.Path, "/first/")
		if first && mode == "retry" {
			panic("first transcript requested again")
		}
		if !first && mode == "failure" {
			status = 503
			body = `{"error":"temporary"}`
		} else {
			word := "secondword"
			if first {
				word = "firstword"
				if mode != "retry" && mode != "failure" {
					word = mode + "word"
				}
			}
			body = fmt.Sprintf(`[{"start":1000,"end":4000,"speaker":"Synthetic","text":"%s","participant_id":null}]`, word)
		}
	default:
		panic("unexpected path")
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(body)), Request: req, ContentLength: int64(len(body))}, nil
}
