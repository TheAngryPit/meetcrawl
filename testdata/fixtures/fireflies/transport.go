package material

import (
	"bytes"
	"encoding/json"
	"github.com/zalando/go-keyring"
	"io"
	"net/http"
	"os"
	"strings"
)

func init() {
	keyring.MockInit()
	if keyring.Set("meetcrawl", "fireflies-api-key", "synthetic-fireflies-marker") != nil {
		panic("key")
	}
	http.DefaultTransport = fireTransport{}
	mediaClient.Transport = fireTransport{}
}

type fireTransport struct{}

func (fireTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	mode := os.Getenv("MEDIA_SCENARIO")
	code := 200
	h := make(http.Header)
	data := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42\x00\x00\x00\x10mdatfixture1")
	if mode == "edit" {
		data[len(data)-1] = '2'
	}
	switch req.URL.Host {
	case "api.fireflies.ai":
		if req.Header.Get("Authorization") != "Bearer synthetic-fireflies-marker" || req.Method != "POST" {
			panic("bad api request")
		}
		body, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(body), "audio_url") {
			panic("wrong query")
		}
		data = []byte(`{"data":{"transcripts":[{"id":"clip","audio_url":null,"video_url":"https://media.cloudfront.net/clip?secret=private-error-marker"}]}}`)
		if mode == "loop" {
			records := make([]map[string]any, 50)
			for i := range records {
				records[i] = map[string]any{"id": "duplicate"}
			}
			data, _ = json.Marshal(map[string]any{"data": map[string]any{"transcripts": records}})
		}
		if mode == "audio" || mode == "invalid" {
			data = []byte(`{"data":{"transcripts":[{"id":"clip","audio_url":"https://media.cloudfront.net/audio?secret=private-error-marker","video_url":null}]}}`)
		}
		if mode == "graphql" {
			data = []byte(`{"errors":[{"message":"private-error-marker"}]}`)
		}
	case "media.cloudfront.net":
		if len(req.Header) != 0 || req.URL.Query().Get("secret") != "private-error-marker" {
			panic("leaked credential")
		}
		if req.URL.Path == "/audio" {
			data = []byte("ID3\x04\x00\x00\x00\x00\x00\x00synthetic-audio")
		}
		if mode == "invalid" {
			data = []byte("<html>sign in</html>")
		}
		if mode == "fail" {
			code = 503
		}
	default:
		panic("unexpected host")
	}
	return &http.Response{StatusCode: code, Header: h, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Request: req}, nil
}
