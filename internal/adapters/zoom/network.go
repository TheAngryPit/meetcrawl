package zoom

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

var errNetwork = errors.New("zoom request failed")

func zoomHost(host string) bool {
	return host == "zoom.us" || strings.HasSuffix(host, ".zoom.us") || host == "zoomgov.com" || strings.HasSuffix(host, ".zoomgov.com")
}

func allowedURL(u *url.URL, initial bool) bool {
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Host != u.Hostname() {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if zoomHost(h) {
		return true
	}
	return !initial && (strings.HasSuffix(h, ".amazonaws.com") || strings.HasSuffix(h, ".cloudfront.net") || h == "storage.googleapis.com")
}

func (a Adapter) httpClient() http.Client {
	if a.client != nil {
		return *a.client
	}
	c := material.MediaClient()
	c.Timeout = 2 * time.Hour
	return c
}

func (a Adapter) list(ctx context.Context, token string) ([]meeting, error) {
	base := "https://api.zoom.us/v2/users/me/recordings"

	client := a.httpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cursor := ""
	seen := map[string]bool{}
	var all []meeting
	expected := -1
	for n := 0; n < 10000; n++ {
		u, err := url.Parse(base)
		if err != nil {
			return nil, errNetwork
		}
		q := u.Query()
		q.Set("from", a.From)
		q.Set("to", a.To)
		q.Set("page_size", "300")
		q.Set("recording_source_type", "cloud_recording_only")
		if cursor != "" {
			q.Set("next_page_token", cursor)
		}
		u.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, errNetwork
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(req)
		if err != nil {
			return nil, errNetwork
		}
		raw, e := io.ReadAll(io.LimitReader(res.Body, (32<<20)+1))
		res.Body.Close()
		var p page
		if e != nil || res.StatusCode != http.StatusOK || len(raw) > 32<<20 || json.Unmarshal(raw, &p) != nil || p.Meetings == nil || p.Total == nil || *p.Total < 0 {
			return nil, errors.New("zoom invalid or incomplete listing")
		}
		if expected < 0 {
			expected = *p.Total
		} else if expected != *p.Total {
			return nil, errors.New("zoom listing changed during pagination")
		}
		all = append(all, p.Meetings...)
		if len(all) > expected {
			return nil, errors.New("zoom listing count mismatch")
		}
		if p.Next == "" {
			if len(all) != expected {
				return nil, errors.New("zoom listing count mismatch")
			}
			return all, nil
		}
		if seen[p.Next] || len(p.Meetings) == 0 || len(p.Next) > 4096 {
			return nil, errors.New("zoom invalid continuation")
		}
		seen[p.Next] = true
		cursor = p.Next
	}
	return nil, errors.New("zoom pagination limit reached")
}

func (a Adapter) download(ctx context.Context, token, location string) (*http.Response, error) {
	u, err := url.Parse(location)
	if err != nil || !allowedURL(u, true) {
		return nil, errNetwork
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errNetwork
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := a.httpClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || !allowedURL(req.URL, false) {
			return errNetwork
		}
		req.Header.Del("Referer")
		req.Header.Del("Authorization")
		if zoomHost(strings.ToLower(req.URL.Hostname())) {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errNetwork
	}
	return res, nil
}
