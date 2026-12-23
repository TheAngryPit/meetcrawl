package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/fathom/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

type downloadFile struct {
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"file_size_bytes"`
	Expires     string `json:"expires_at"`
}
type downloadStatus struct {
	ID          string        `json:"download_id"`
	RecordingID int64         `json:"recording_id"`
	Status      string        `json:"status"`
	Video       *downloadFile `json:"video"`
	Audio       *downloadFile `json:"audio"`
}

// CaptureRecordings lists every visible meeting before requesting downloads.
// A request only asks Fathom to generate a download and provides no destination URL.
func (c *LiveClient) CaptureRecordings(ctx context.Context, sink *material.Capture) error {
	rows, err := c.listMeetings(ctx)
	if err != nil {
		sink.ListingFailed()
		return errors.New("fathom listing failed")
	}
	return material.VisitRecordings(sink, rows, func(m MeetingSummary) string { return strconv.FormatInt(m.RecordingID, 10) }, func(row MeetingSummary) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := wait(ctx, time.Second); err != nil {
			return err
		}
		status, reason := c.download(ctx, row.RecordingID)
		if reason != "" {
			sink.Skip(reason)
			return nil
		}
		file, asset, reason := selectFile(status)
		if reason != "" {
			sink.Skip(reason)
			return nil
		}
		c.captureFile(ctx, sink, row.RecordingID, asset, *file)
		return ctx.Err()
	})
}

func (c *LiveClient) captureFile(ctx context.Context, sink *material.Capture, id int64, asset string, file downloadFile) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	response, err := material.OpenMedia(ctx, file.URL, "fathom")
	if err != nil {
		sink.Skip(material.Failed)
		return
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		sink.Skip(material.Missing)
		return
	}
	if response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusUnauthorized {
		sink.Skip(material.DownloadDenied)
		return
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Range") != "" || response.ContentLength > 0 && response.ContentLength != file.Size {
		sink.Skip(material.Failed)
		return
	}
	addRecording(sink, id, asset, file, response.Body)
}

func (c *LiveClient) download(ctx context.Context, recordingID int64) (downloadStatus, material.Reason) {
	var status downloadStatus
	path := "/recordings/" + strconv.FormatInt(recordingID, 10) + "/download"
	if err := c.postDownload(ctx, path, &status); err != nil {
		return status, downloadReason(err)
	}
	for attempt := 0; ; attempt++ {
		if status.RecordingID != recordingID || !validDownloadID(status.ID) {
			return status, material.Invalid
		}
		switch status.Status {
		case "completed":
			return status, ""
		case "failed", "expired":
			return status, material.Failed
		case "processing":
			if attempt == 30 {
				return status, material.Failed
			}
			if err := wait(ctx, 2*time.Second); err != nil {
				return status, material.Failed
			}
			var next downloadStatus
			if err := c.getJSON(ctx, "/recordings/"+strconv.FormatInt(recordingID, 10)+"/downloads/"+url.PathEscape(status.ID), &next); err != nil {
				return status, downloadReason(err)
			}
			if next.ID != status.ID {
				return status, material.Invalid
			}
			status = next
		default:
			return status, material.Invalid
		}
	}
}

func validDownloadID(id string) bool {
	if id == "" || len(id) > 200 {
		return false
	}
	for _, ch := range id {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

var errNoMedia = errors.New("fathom recording has no downloadable media")

func downloadReason(err error) material.Reason {
	if errors.Is(err, errNoMedia) {
		return material.Unavailable
	}
	var auth *AuthError
	if errors.As(err, &auth) && auth.Status == http.StatusForbidden {
		return material.DownloadDenied
	}
	return material.Failed
}

func wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *LiveClient) postDownload(ctx context.Context, path string, out *downloadStatus) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.baseURL, "/")+path, strings.NewReader("{}"))
	if err != nil {
		return errors.New("fathom download request failed")
	}
	req.Header.Set("X-Api-Key", c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("fathom download request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return &AuthError{Status: resp.StatusCode}
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		return errNoMedia
	}
	if resp.StatusCode != http.StatusAccepted {
		return errors.New("fathom download request rejected")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return errors.New("fathom download response invalid")
	}
	return nil
}

func selectFile(status downloadStatus) (*downloadFile, string, material.Reason) {
	if (status.Video == nil) == (status.Audio == nil) {
		return nil, "", material.Invalid
	}
	file, asset := status.Video, "video"
	if file == nil {
		file, asset = status.Audio, "audio"
	}
	if file.Size <= 0 || file.Size > material.MaxSize || file.URL == "" {
		return nil, "", material.Invalid
	}
	expiry, err := time.Parse(time.RFC3339, file.Expires)
	if err != nil || !expiry.After(time.Now()) {
		return nil, "", material.Invalid
	}
	if asset == "video" && file.ContentType != "video/mp4" || asset == "audio" && file.ContentType != "audio/mpeg" && file.ContentType != "audio/mp4" && file.ContentType != "audio/wav" {
		return nil, "", material.Unsupported
	}
	return file, asset, ""
}

func addRecording(sink *material.Capture, id int64, asset string, file downloadFile, body io.Reader) {
	r := bufio.NewReader(body)
	head, err := r.Peek(12)
	valid := err == nil
	if valid {
		switch file.ContentType {
		case "video/mp4", "audio/mp4":
			valid = string(head[4:8]) == "ftyp"
		case "audio/mpeg":
			valid = string(head[:3]) == "ID3" || head[0] == 0xff && head[1]&0xe6 == 0xe2
		case "audio/wav":
			valid = string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE"
		default:
			valid = false
		}
	}
	if !valid {
		sink.Skip(material.Invalid)
		return
	}
	recordingID := strconv.FormatInt(id, 10)
	sink.Add(material.File{SourceID: recordingID, AssetID: asset, Revision: fmt.Sprintf("%s:%d", asset, file.Size), Kind: "recording", ContentType: file.ContentType, Size: file.Size}, r)
}

type fixtureRecording struct {
	ID          int64  `json:"recording_id"`
	File        string `json:"file"`
	ContentType string `json:"content_type"`
}

func CaptureFixtureFiles(ctx context.Context, dir string, sink *material.Capture) error {
	rawManifest, err := fixtureio.Read(dir, "manifest.json", 1<<20)
	var manifest fixture.Manifest
	if err != nil || json.Unmarshal(rawManifest, &manifest) != nil || fixture.Validate(manifest) != nil {
		sink.ListingFailed()
		return errors.New("fathom fixture listing failed")
	}
	rows := manifest.Meetings
	raw, err := fixtureio.Read(dir, "media.json", 1<<20)
	if err != nil {
		sink.ListingFailed()
		return errors.New("fathom fixture media missing")
	}
	var media []fixtureRecording
	if json.Unmarshal(raw, &media) != nil || media == nil {
		sink.ListingFailed()
		return errors.New("fathom fixture media invalid")
	}
	seen := map[int64]fixtureRecording{}
	for _, f := range media {
		if f.ID <= 0 || seen[f.ID].ID != 0 {
			sink.ListingFailed()
			return errors.New("fathom fixture media identity invalid")
		}
		seen[f.ID] = f
	}
	listed := make(map[int64]bool, len(rows))
	for _, row := range rows {
		listed[row.RecordingID] = true
	}
	for id := range seen {
		if !listed[id] {
			sink.ListingFailed()
			return errors.New("fathom fixture media identity not listed")
		}
	}
	for _, row := range rows {
		f, ok := seen[row.RecordingID]
		if !ok {
			sink.Skip(material.Unavailable)
			continue
		}
		data, err := fixtureio.Read(dir, f.File, 16<<20)
		if err == nil && strings.HasSuffix(f.File, ".b64") {
			data, err = base64.StdEncoding.DecodeString(string(data))
		}
		if err != nil {
			sink.Skip(material.Failed)
			continue
		}
		asset := "video"
		if strings.HasPrefix(f.ContentType, "audio/") {
			asset = "audio"
		}
		addRecording(sink, f.ID, asset, downloadFile{Size: int64(len(data)), ContentType: f.ContentType}, bytes.NewReader(data))
	}
	return ctx.Err()
}
