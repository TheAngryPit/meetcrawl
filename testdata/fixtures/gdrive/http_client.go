package oauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/zalando/go-keyring"
)

func HTTPClient(_ context.Context, _ string, store TokenStore) (*http.Client, error) {
	if os.Getenv("MEDIA_SCENARIO") == "profile" {
		keyring.MockInit()
		if err := keyring.Set("gmeetcrawl", "oauth-token-alpha", `{"access_token":"synthetic-profile"}`); err != nil {
			return nil, err
		}
		tok, err := store.Load()
		if err != nil || tok.AccessToken != "synthetic-profile" {
			return nil, fmt.Errorf("profile login unavailable")
		}
	}
	return &http.Client{Transport: &driveTransport{scenario: os.Getenv("MEDIA_SCENARIO")}}, nil
}

type driveTransport struct {
	scenario string
	requests int
}

func (d *driveTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	d.requests++
	if d.requests > 12 || req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "www.googleapis.com" {
		panic("unexpected Drive request")
	}
	q := req.URL.Query()
	data := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42\x00\x00\x00\x10mdatfixture1")
	if d.scenario == "edit" {
		data[len(data)-1] = '2'
	}
	pdf := []byte("%PDF-1.6\nsynthetic attachment\n%%EOF\n")
	if d.scenario == "pdf-broken" {
		pdf = []byte("%PDF-1.6\nmissing footer")
	}
	recording := func(id string, allowed bool) map[string]any {
		return map[string]any{"id": id, "name": "private-clip.mp4", "mimeType": "video/mp4",
			"version": "5", "size": fmt.Sprint(len(data)), "sha256Checksum": fmt.Sprintf("%x", sha256.Sum256(data)),
			"capabilities": map[string]bool{"canDownload": allowed}}
	}
	jsonBody := func(value any) []byte {
		b, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		return b
	}
	var body []byte
	code := 200
	headers := http.Header{"Content-Type": {"application/json"}}
	switch req.URL.Path {
	case "/drive/v3/files":
		query := q.Get("q")
		if !strings.Contains(query, "trashed") {
			panic("unscoped list")
		}
		switch {
		case strings.Contains(query, "'root' in parents") && strings.Contains(query, "Google Meet"):
			body = []byte(`{"files":[{"id":"meet-folder"}]}`)
			if d.scenario == "ambiguous" {
				body = []byte(`{"files":[{"id":"meet-folder"},{"id":"other"}]}`)
			} else if q.Get("pageToken") == "" && d.scenario == "empty-page" {
				body = []byte(`{"files":[],"nextPageToken":"continue"}`)
			}
		case strings.Contains(query, "'meet-folder' in parents"):
			switch d.scenario {
			case "incomplete":
				body = jsonBody(map[string]any{"incompleteSearch": true, "files": []any{recording("clip", true)}})
			case "repeated":
				body = []byte(`{"nextPageToken":"same","files":[]}`)
			default:
				if q.Get("pageToken") == "" {
					body = []byte(`{"files":[],"nextPageToken":"next"}`)
				} else if q.Get("pageToken") == "next" {
					body = []byte(`{"files":[{"id":"nested","name":"Folder","mimeType":"application/vnd.google-apps.folder"}]}`)
					if d.scenario == "sibling" {
						body = []byte(`{"files":[{"id":"broken","mimeType":"application/vnd.google-apps.folder"},{"id":"nested","mimeType":"application/vnd.google-apps.folder"}]}`)
					}
				} else {
					panic("unexpected continuation")
				}
			}
		case strings.Contains(query, "'broken' in parents"):
			body = []byte(`{"incompleteSearch":true}`)
		case strings.Contains(query, "'nested' in parents"):
			if !strings.Contains(q.Get("fields"), "canDownload") || !strings.Contains(q.Get("fields"), "sha256Checksum") {
				panic("missing Drive metadata")
			}
			if strings.HasPrefix(d.scenario, "pdf") {
				attachment := recording("pdf", true)
				attachment["mimeType"] = "application/pdf"
				attachment["name"] = "private-attachment.pdf"
				attachment["size"] = fmt.Sprint(len(pdf))
				attachment["sha256Checksum"] = fmt.Sprintf("%x", sha256.Sum256(pdf))
				body = jsonBody(map[string]any{"files": []any{attachment}})
				break
			}
			clip := recording("clip", true)
			switch d.scenario {
			case "damaged", "truncated", "redirect":
				clip["version"] = "9"
			}
			if d.scenario == "no-hash" || d.scenario == "changed" {
				delete(clip, "sha256Checksum")
			}
			body = jsonBody(map[string]any{"files": []any{clip, clip, recording("withheld", false), recording("gone", true),
				map[string]string{"id": "meet-folder", "mimeType": "application/vnd.google-apps.folder"},
				map[string]string{"id": "shortcut", "mimeType": "application/vnd.google-apps.shortcut"}}})
		default:
			panic("unexpected folder")
		}
	case "/drive/v3/files/pdf":
		if d.scenario == "pdf-disabled" || d.scenario == "pdf-reuse" || q.Get("alt") != "media" {
			panic("unexpected PDF download")
		}
		headers.Set("Content-Type", "application/pdf")
		body = pdf
	case "/drive/v3/files/gone":
		code = 404
		body = []byte(`{"error":{"code":404,"message":"private-error-marker"}}`)
		if d.scenario == "quota" || d.scenario == "forbidden" {
			reason := "userRateLimitExceeded"
			if d.scenario == "forbidden" {
				reason = "insufficientFilePermissions"
			}
			code = 403
			body = []byte(fmt.Sprintf(`{"error":{"code":403,"message":"private-error-marker","errors":[{"reason":"%s"}]}}`, reason))
		}
	case "/drive/v3/files/clip":
		if d.scenario == "resume" {
			panic("completed recording downloaded twice")
		}
		if q.Get("alt") != "media" {
			body = jsonBody(recording("clip", true))
			if d.scenario == "changed" {
				body = []byte(`{"version":"6"}`)
			}
			break
		}
		headers.Set("Content-Type", "video/mp4")
		body = data
		switch d.scenario {
		case "truncated":
			body = body[:len(body)-1]
		case "damaged":
			body[len(body)-1] = 'X'
		case "redirect":
			code = 302
			headers.Set("Location", "https://example.invalid/private-error-marker")
		}
	default:
		panic("unexpected file or denied download")
	}
	return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: headers, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: req}, nil
}
