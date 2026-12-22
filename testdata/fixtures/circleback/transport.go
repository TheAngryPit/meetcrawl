package material

import (
	"bytes"
	"github.com/zalando/go-keyring"
	"io"
	"net/http"
	"os"
)

func init() {
	keyring.MockInit()
	if keyring.Set("meetcrawl", "circleback-api-key", "synthetic-circleback-marker") != nil {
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
	case "circleback.ai":
		if req.Header.Get("Authorization") != "Bearer synthetic-circleback-marker" || req.Method != "GET" {
			panic("bad api request")
		}
		data = []byte(`[{"id":"clip","url":"https://private.invalid/no","recordingUrl":"https://storage.googleapis.com/circleback-recordings/clip?secret=private-error-marker"},{"id":"none","recordingUrl":null}]`)
		if mode == "paged" && req.URL.Query().Get("cursor") == "" {
			data = []byte(`[]`)
			h.Set("Link", `</api/meetings?cursor=next>; rel=next`)
		}
		if mode == "loop" && req.URL.Query().Get("cursor") != "" {
			data = []byte(`[]`)
		}
		if mode == "loop" {
			h.Set("Link", `</api/meetings?cursor=next>; rel="next"`)
		}
		if mode == "broken" {
			h.Set("Link", `</api/meetings>; rel="next"`)
		}
		if mode == "invalid" {
			data = []byte(`{}`)
		}
	case "storage.googleapis.com":
		if len(req.Header) != 0 || req.URL.Query().Get("secret") != "private-error-marker" {
			panic("leaked credential")
		}
		if mode == "fail" {
			code = 503
		}

	default:
		panic("unexpected host")
	}
	return &http.Response{StatusCode: code, Header: h, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Request: req}, nil
}
