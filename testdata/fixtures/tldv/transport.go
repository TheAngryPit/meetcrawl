package material

import (
	"bytes"
	"encoding/json"
	"github.com/zalando/go-keyring"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

func init() {
	keyring.MockInit()
	if keyring.Set("meetcrawl", "tldv-api-key", "synthetic-tldv-key") != nil {
		panic("key")
	}
	http.DefaultTransport = offlineTldv{}
	mediaClient.Transport = offlineTldv{}
}

type offlineTldv struct{}

func (offlineTldv) RoundTrip(req *http.Request) (*http.Response, error) {
	mode := os.Getenv("MEDIA_SCENARIO")
	code := 200
	h := make(http.Header)
	data := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42\x00\x00\x00\x10mdatfixture1")
	if mode == "edit" {
		data[len(data)-1] = '2'
	}
	switch req.URL.Host {
	case "pasta.tldv.io":
		if req.Header.Get("x-api-key") != "synthetic-tldv-key" || req.Method != "GET" {
			panic("auth")
		}
		if req.URL.Path == "/v1alpha1/meetings" {
			data = []byte(`{"page":1,"pages":1,"total":1,"pageSize":100,"results":[{"id":"clip"}]}`)
			if mode == "history" {
				q := req.URL.Query()
				page, _ := strconv.Atoi(q.Get("page"))
				start, total := 0, 10001
				if q.Get("from") != "" {
					if strings.HasPrefix(q.Get("from"), "1970-") {
						total = 5000
					} else {
						start, total = 5000, 5001
					}
				} else if page > 1 {
					code = 400
					break
				}
				var rows []map[string]string
				for i := (page - 1) * 100; i < min(page*100, total); i++ {
					id := "missing-" + strconv.Itoa(start+i)
					if start+i == 0 {
						id = "clip"
					}
					rows = append(rows, map[string]string{"id": id})
				}
				data, _ = json.Marshal(map[string]any{"results": rows, "page": page, "pages": (total + 99) / 100, "total": total, "pageSize": 100})
			}
			if mode == "missing" {
				data = []byte(`{"page":1,"pages":1,"total":2,"results":[{"id":"clip"}]}`)
			}
			if mode == "duplicate" {
				data = []byte(`{"page":1,"pages":1,"total":2,"results":[{"id":"clip"},{"id":"clip"}]}`)
			}
		} else if mode == "history" && strings.HasPrefix(req.URL.Path, "/v1alpha1/meetings/missing-") {
			code = 404
		} else if strings.HasSuffix(req.URL.Path, "/clip/download") {
			code = 302
			h.Set("Location", "https://media.cloudfront.net/clip?secret=private-error-marker")
			if mode == "unsafe" {
				h.Set("Location", "https://localhost/")
			}
		} else {
			panic("path")
		}
	case "media.cloudfront.net":
		if len(req.Header) != 0 || req.URL.Query().Get("secret") != "private-error-marker" {
			panic("credentials")
		}
		if mode == "failure" {
			code = 503
		}
	default:
		panic("host")
	}
	return &http.Response{StatusCode: code, Header: h, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Request: req}, nil
}
