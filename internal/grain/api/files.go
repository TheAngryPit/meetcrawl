package api

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

func (c *LiveClient) CaptureRecordings(ctx context.Context, sink *material.Capture) error {
	var transferErr error
	err := c.walkRecordings(ctx, func(recording Recording) error {
		if e := c.captureRecording(ctx, recording.ID, sink); e != nil && transferErr == nil {
			transferErr = e
		}
		return nil
	})
	if err != nil {
		sink.ListingFailed()
		return errors.New("grain listing failed")
	}
	return transferErr
}

func (c *LiveClient) walkRecordings(ctx context.Context, visit func(Recording) error) error {
	seenIDs, seenCursors := map[string]bool{}, map[string]bool{}
	cursor := ""
	for {
		body := map[string]any{"include": map[string]bool{"calendar_event": true}}
		if cursor != "" {
			body["cursor"] = cursor
		}
		var page ListRecordingsResponse
		if err := c.postJSON(ctx, "/recordings", body, &page); err != nil {
			return err
		}
		if page.Recordings == nil {
			return errors.New("grain missing recordings list")
		}
		for _, recording := range page.Recordings {
			id := recording.ID
			if !safeRecordingID(id) {
				return errors.New("grain invalid recording identity")
			}
			if seenIDs[id] {
				continue
			}
			seenIDs[id] = true
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := visit(recording); err != nil {
				return err
			}
		}
		if page.Cursor == nil || *page.Cursor == "" {
			break
		}
		cursor = *page.Cursor
		if strings.TrimSpace(cursor) != cursor || seenCursors[cursor] {
			return errors.New("grain invalid pagination cursor")
		}
		seenCursors[cursor] = true
	}
	return ctx.Err()
}

func safeRecordingID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func (c *LiveClient) captureRecording(ctx context.Context, id string, sink *material.Capture) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/recordings/"+id+"/download", nil)
	if err != nil {
		sink.Skip(material.Failed)
		return nil
	}
	c.applyHeaders(req)
	client := *c.http
	client.Timeout = 0
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		sink.Skip(material.Failed)
		return nil
	}
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		location := resp.Header.Get("Location")
		resp.Body.Close()
		resp, err = material.OpenMedia(ctx, location, "grain")
		if err != nil {
			sink.Skip(material.Failed)
			return nil
		}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		sink.Skip(material.Missing)
		return nil
	case http.StatusOK:
	default:
		sink.Skip(material.Failed)
		return nil
	}
	if resp.ContentLength == 0 || resp.ContentLength > material.MaxSize || resp.Header.Get("Content-Range") != "" {
		sink.Skip(material.Invalid)
		return nil
	}
	reader := bufio.NewReader(resp.Body)
	header, err := reader.Peek(12)
	if err != nil || string(header[4:8]) != "ftyp" {
		sink.Skip(material.Invalid)
		return nil
	}
	f := material.File{SourceID: id, AssetID: "recording", Revision: "provider-unspecified", Kind: "recording", ContentType: "video/mp4", Size: resp.ContentLength}
	return sink.Add(f, reader)
}
