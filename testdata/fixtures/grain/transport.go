package material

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
	if err := keyring.Set("meetcrawl", "grain-pat", "synthetic-grain-marker"); err != nil {
		panic(err)
	}
	http.DefaultTransport = grainTransport{}
	mediaClient.Transport = grainTransport{}
}

type grainTransport struct{}

func (grainTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	mode := os.Getenv("MEDIA_SCENARIO")
	code := 200
	h := make(http.Header)
	body := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42\x00\x00\x00\x10mdatfixture1")
	if mode == "edit" {
		body[len(body)-1] = '2'
	}
	if req.URL.Scheme != "https" {
		panic("unexpected transport")
	}
	switch req.URL.Host {
	case "api.grain.com":
		if req.Header.Get("Authorization") != "Bearer synthetic-grain-marker" || req.Header.Get("Public-Api-Version") == "" {
			panic("invalid authorization")
		}
		switch req.URL.Path {
		case "/_/public-api/v2/recordings":
			if req.Method != "POST" {
				panic("unexpected listing")
			}
			raw, _ := io.ReadAll(req.Body)
			body = []byte(`{"cursor":"next","recordings":[{"id":"clip"},{"id":"clip"}]}`)
			if strings.Contains(string(raw), `"cursor":"next"`) && mode != "loop" {
				body = []byte(`{"cursor":null,"recordings":[{"id":"gone"}]}`)
			}
			if mode == "malformed" {
				body = []byte(`{"cursor":null}`)
			}
		case "/_/public-api/v2/recordings/clip/download":
			if req.Method != "GET" {
				panic("unexpected download")
			}
			if mode != "direct" {
				code = 302
				h.Set("Location", "https://media.grain.com/clip?signature=private-error-marker")
				if mode == "unsafe" {
					h.Set("Location", "https://localhost/clip")
				}
			}
		case "/_/public-api/v2/recordings/gone/download":
			code = 404
		default:
			panic("unexpected API request")
		}
	case "media.grain.com":
		if req.Method != "GET" || len(req.Header) != 0 || req.URL.Query().Get("signature") != "private-error-marker" {
			panic("credential or redirect error")
		}
		switch mode {
		case "partial":
			h.Set("Content-Range", "bytes 0-39/90")
		case "bad":
			body = []byte("<html>login required</html>")
		case "hop":
			code = 302
			h.Set("Location", "https://media.grain.com/again")
		}
	default:
		panic("untrusted destination")
	}
	return &http.Response{StatusCode: code, Header: h, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}
