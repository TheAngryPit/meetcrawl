package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (c *LiveClient) CaptureRecordings(ctx context.Context, sink *material.Capture) error {
	seen := map[string]bool{}
	total := -1
	for page := 1; ; page++ {
		var data MeetingListResponse
		if err := c.getJSON(ctx, apiPrefix+"/meetings?page="+strconv.Itoa(page)+"&limit=100", &data); err != nil || data.Results == nil || data.Page != page || data.Pages < 1 || data.Total < 0 || (total >= 0 && total != data.Total) {
			sink.ListingFailed()
			return errors.New("tldv incomplete listing")
		}
		total = data.Total
		for _, m := range data.Results {
			if strings.TrimSpace(m.ID) == "" || len(m.ID) > 200 || strings.ContainsAny(m.ID, "/\\?#\r\n\x00") || m.ID == "." || m.ID == ".." || seen[m.ID] {
				sink.ListingFailed()
				return errors.New("tldv invalid or repeated identity")
			}
			seen[m.ID] = true
			if ctx.Err() != nil {
				return ctx.Err()
			}
			c.captureRecording(ctx, m.ID, sink)
		}
		if len(seen) > total || (page >= data.Pages && len(seen) != total) || (page < data.Pages && len(data.Results) == 0) {
			sink.ListingFailed()
			return errors.New("tldv incomplete listing")
		}
		if page >= data.Pages {
			return ctx.Err()
		}
	}
}

func (c *LiveClient) captureRecording(ctx context.Context, id string, sink *material.Capture) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+apiPrefix+"/meetings/"+url.PathEscape(id)+"/download", nil)
	if err != nil {
		sink.Skip(material.Failed)
		return
	}
	req.Header.Set("x-api-key", c.token)
	client := *c.http
	client.Timeout = 0
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		sink.Skip(material.Failed)
		return
	}
	if res.StatusCode == http.StatusNotFound {
		res.Body.Close()
		sink.Skip(material.Missing)
		return
	}
	if res.StatusCode != http.StatusFound {
		res.Body.Close()
		sink.Skip(material.Failed)
		return
	}
	location := res.Header.Get("Location")
	res.Body.Close()
	if location == "" {
		sink.Skip(material.Failed)
		return
	}
	sink.Download(ctx, "tldv", id, "recording", &location)
}
