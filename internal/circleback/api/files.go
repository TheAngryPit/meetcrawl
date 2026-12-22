package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (c *LiveClient) CaptureRecordings(ctx context.Context, sink *material.Capture) error {
	cursor := ""
	seen := map[string]bool{}
	ids := map[string]bool{}
	for {
		path := c.baseURL + "/meetings"
		if cursor != "" {
			path += "?" + url.Values{"cursor": {cursor}}.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			sink.ListingFailed()
			return errors.New("circleback listing failed")
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		client := *c.http
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, err := client.Do(req)
		if err != nil {
			sink.ListingFailed()
			return errors.New("circleback listing failed")
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, (32<<20)+1))
		res.Body.Close()
		var rows []struct {
			ID        string  `json:"id"`
			Recording *string `json:"recordingUrl"`
		}
		if err != nil || res.StatusCode != http.StatusOK || len(raw) > 32<<20 || json.Unmarshal(raw, &rows) != nil || rows == nil {
			sink.ListingFailed()
			return errors.New("circleback listing failed")
		}
		for _, row := range rows {
			if strings.TrimSpace(row.ID) == "" || strings.ContainsAny(row.ID, "\r\n\x00") || ids[row.ID] {
				sink.ListingFailed()
				return errors.New("circleback invalid or repeated identity")
			}
			ids[row.ID] = true
			sink.Download(ctx, "circleback", row.ID, "recording", row.Recording)
		}
		next, err := mediaCursor(res.Header.Values("Link"))
		if err != nil {
			sink.ListingFailed()
			return err
		}
		if next == "" {
			return ctx.Err()
		}
		if seen[next] {
			sink.ListingFailed()
			return errors.New("circleback repeated continuation")
		}
		seen[next] = true
		cursor = next
	}
}

func mediaCursor(headers []string) (string, error) {
	var next string
	invalid := errors.New("circleback invalid continuation")
	for _, line := range headers {
		for _, part := range strings.Split(line, ",") {
			target, params, ok := strings.Cut(strings.TrimSpace(part), ">")
			if !ok || !strings.HasPrefix(target, "<") {
				return "", invalid
			}
			found := false
			for _, param := range strings.Split(params, ";") {
				key, v, ok := strings.Cut(param, "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(key), "rel") {
					continue
				}
				found = true
				for _, rel := range strings.Fields(strings.Trim(strings.TrimSpace(v), `"`)) {
					if !strings.EqualFold(rel, "next") {
						continue
					}
					u, err := url.Parse(target[1:])
					if err != nil || next != "" {
						return "", invalid
					}
					q, err := url.ParseQuery(u.RawQuery)
					if err != nil || len(q["cursor"]) != 1 || strings.TrimSpace(q.Get("cursor")) == "" {
						return "", invalid
					}
					next = q.Get("cursor")
				}
			}
			if !found {
				return "", invalid
			}
		}
	}
	return next, nil
}
