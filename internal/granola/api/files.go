package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/material"
)

type FileClient interface {
	CaptureFiles(context.Context, *material.Capture, bool) error
}

type attachment struct {
	ID          string  `json:"id"`
	Object      string  `json:"object"`
	Type        string  `json:"type"`
	URL         string  `json:"url"`
	Expires     *string `json:"url_expires_at"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	CapturedAt  string  `json:"captured_at"`
	Description string  `json:"description"`
}
type noteFiles struct {
	ID          string          `json:"id"`
	UpdatedAt   string          `json:"updated_at"`
	Summary     json.RawMessage `json:"summary_markdown"`
	SummaryText json.RawMessage `json:"summary_text"`
	Private     json.RawMessage `json:"private_notes_markdown"`
	PrivateText json.RawMessage `json:"private_notes_text"`
	Attachments []attachment    `json:"attachments"`
}

func parseFileNote(raw []byte, id string, includePrivate bool) (noteFiles, error) {
	var note noteFiles
	if json.Unmarshal(raw, &note) != nil || note.ID != id || len(note.Summary) == 0 || len(note.SummaryText) == 0 || note.Attachments == nil || includePrivate && (len(note.Private) == 0 || len(note.PrivateText) == 0) {
		return note, errors.New("granola invalid note file listing")
	}
	for _, field := range []json.RawMessage{note.Summary, note.SummaryText, note.Private, note.PrivateText} {
		if len(field) == 0 || string(field) == "null" {
			continue
		}
		var text string
		if json.Unmarshal(field, &text) != nil {
			return note, errors.New("granola invalid note text")
		}
	}
	seen := map[string]bool{}
	for _, a := range note.Attachments {
		if a.ID == "" || len(a.ID) > 200 || strings.ContainsAny(a.ID, "/\\:\r\n\x00") || strings.Contains(a.ID, "://") || a.Object != "attachment" || seen[a.ID] {
			return note, errors.New("granola invalid attachment identity")
		}
		if (a.Type == "photo" || a.Type == "screenshot") && (a.URL == "" || a.Width <= 0 || a.Height <= 0) {
			return note, errors.New("granola invalid attachment metadata")
		}
		seen[a.ID] = true
	}
	return note, nil
}

func (c *LiveClient) fileNote(ctx context.Context, id string, includePrivate bool) (noteFiles, error) {
	// The response contains short-lived links. It is never logged or stored.
	var raw json.RawMessage
	if err := c.getJSON(ctx, "/v1/notes/"+id, &raw); err != nil {
		return noteFiles{}, err
	}
	return parseFileNote(raw, id, includePrivate)
}

func (c *LiveClient) CaptureFiles(ctx context.Context, sink *material.Capture, includePrivate bool) error {
	notes, err := c.listNotes(ctx)
	if err != nil {
		sink.ListingFailed()
		return errors.New("granola note listing failed")
	}
	return material.VisitRecordings(sink, notes, func(n NoteSummary) string { return n.ID }, func(n NoteSummary) error {
		detail, err := c.fileNote(ctx, n.ID, includePrivate)
		if err != nil || detail.UpdatedAt != n.UpdatedAt {
			sink.ListingFailed()
			return errors.New("granola note files unavailable or changed during listing")
		}
		captureText(sink, n, detail, includePrivate)
		for _, a := range detail.Attachments {
			c.captureAttachment(ctx, sink, n, a, includePrivate)
		}
		return ctx.Err()
	})
}

func captureAttachmentMetadata(sink *material.Capture, n NoteSummary, a attachment) {
	metadata := struct {
		ID          string `json:"id"`
		Type        string `json:"type"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		CapturedAt  string `json:"captured_at,omitempty"`
		Description string `json:"description,omitempty"`
	}{a.ID, a.Type, a.Width, a.Height, a.CapturedAt, a.Description}
	data, err := json.Marshal(metadata)
	if err != nil {
		sink.Skip(material.Failed)
		return
	}
	rev := n.UpdatedAt
	if rev == "" {
		rev = n.CreatedAt
	}
	_ = sink.Add(material.File{SourceID: n.ID, AssetID: "metadata:" + a.ID, Revision: rev, Kind: "attachment", ContentType: "application/json", Size: int64(len(data))}, bytes.NewReader(data))
}

func (c *LiveClient) captureAttachment(parent context.Context, sink *material.Capture, n NoteSummary, a attachment, includePrivate bool) {
	if a.Type != "photo" && a.Type != "screenshot" {
		sink.Skip(material.Unsupported)
		return
	}
	captureAttachmentMetadata(sink, n, a)
	ctx, cancel := context.WithTimeout(parent, 2*time.Hour)
	defer cancel()
	current := a
	var err error
	if expired(current) {
		current, err = c.refreshAttachment(ctx, n.ID, n.UpdatedAt, a.ID, includePrivate)
		if err != nil {
			sink.Skip(material.Unavailable)
			return
		}
		if !sameAttachmentMetadata(a, current) {
			sink.Skip(material.Invalid)
			return
		}
	}
	resp, err := openAttachment(ctx, current)
	if err == nil && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized) {
		resp.Body.Close()
		current, err = c.refreshAttachment(ctx, n.ID, n.UpdatedAt, a.ID, includePrivate)
		if err == nil && !sameAttachmentMetadata(a, current) {
			sink.Skip(material.Invalid)
			return
		}
		if err == nil {
			resp, err = openAttachment(ctx, current)
		}
	}
	if err != nil {
		sink.Skip(material.Failed)
		return
	}
	captureResponse(sink, n, current, resp)
}

func sameAttachmentMetadata(a, b attachment) bool {
	return a.ID == b.ID && a.Type == b.Type && a.Width == b.Width && a.Height == b.Height && a.CapturedAt == b.CapturedAt && a.Description == b.Description
}

func expired(a attachment) bool {
	if a.Expires == nil {
		return false
	}
	t, err := time.Parse(time.RFC3339, *a.Expires)
	return err != nil || !t.After(time.Now())
}
func (c *LiveClient) refreshAttachment(ctx context.Context, noteID, revision, attachmentID string, includePrivate bool) (attachment, error) {
	note, err := c.fileNote(ctx, noteID, includePrivate)
	if err != nil {
		return attachment{}, err
	}
	if note.UpdatedAt != revision {
		return attachment{}, errors.New("granola note changed during download")
	}
	for _, a := range note.Attachments {
		if a.ID == attachmentID && (a.Type == "photo" || a.Type == "screenshot") && !expired(a) {
			return a, nil
		}
	}
	return attachment{}, errors.New("granola attachment unavailable")
}
func openAttachment(ctx context.Context, a attachment) (*http.Response, error) {
	if expired(a) {
		return nil, errors.New("granola attachment expired")
	}
	return material.OpenMedia(ctx, a.URL, "granola")
}
func captureResponse(sink *material.Capture, n NoteSummary, a attachment, resp *http.Response) {
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		sink.Skip(material.Missing)
		return
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		sink.Skip(material.DownloadDenied)
		return
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Range") != "" || resp.ContentLength == 0 || resp.ContentLength > material.MaxSize {
		sink.Skip(material.Failed)
		return
	}
	captureImage(sink, n, a, resp.Body, resp.ContentLength)
}
func captureImage(sink *material.Capture, n NoteSummary, a attachment, reader io.Reader, size int64) {
	const maxImageBytes int64 = 32 << 20
	const maxPixels = 20_000_000
	if size > maxImageBytes {
		sink.Skip(material.Invalid)
		return
	}
	tmp, err := os.CreateTemp("", "meetcrawl-image-*")
	if err != nil {
		sink.Skip(material.Failed)
		return
	}
	defer tmp.Close()
	if err = os.Remove(tmp.Name()); err != nil {
		sink.Skip(material.Failed)
		return
	}
	count, err := io.Copy(tmp, io.LimitReader(reader, maxImageBytes+1))
	if err != nil || count <= 0 || count > maxImageBytes || size >= 0 && count != size {
		sink.Skip(material.Invalid)
		return
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		sink.Skip(material.Failed)
		return
	}
	cfg, format, err := image.DecodeConfig(tmp)
	if err != nil || cfg.Width != a.Width || cfg.Height != a.Height || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		sink.Skip(material.Invalid)
		return
	}
	contentType := map[string]string{"png": "image/png", "jpeg": "image/jpeg"}[format]
	if contentType == "" {
		sink.Skip(material.Unsupported)
		return
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		sink.Skip(material.Failed)
		return
	}
	if _, _, err = image.Decode(tmp); err != nil {
		sink.Skip(material.Invalid)
		return
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		sink.Skip(material.Failed)
		return
	}
	rev := n.UpdatedAt
	if rev == "" {
		rev = n.CreatedAt
	}
	_ = sink.Add(material.File{SourceID: n.ID, AssetID: a.ID, Revision: rev, Kind: "attachment", ContentType: contentType, Size: count}, tmp)
}

func captureText(sink *material.Capture, n NoteSummary, note noteFiles, includePrivate bool) {
	rev := n.UpdatedAt
	if rev == "" {
		rev = n.CreatedAt
	}
	save := func(name, mime string, raw json.RawMessage) bool {
		if len(raw) == 0 || string(raw) == "null" {
			return false
		}
		var text string
		if json.Unmarshal(raw, &text) != nil || text == "" {
			return false
		}
		_ = sink.Add(material.File{SourceID: n.ID, AssetID: name, Name: name, Revision: rev, Kind: "attachment", ContentType: mime, Size: int64(len(text))}, strings.NewReader(text))
		return true
	}
	markdown := save("summary.md", "text/markdown", note.Summary)
	plain := save("summary.txt", "text/plain", note.SummaryText)
	if !markdown && !plain {
		sink.Skip(material.Unavailable)
	}
	if includePrivate {
		save("private-notes.md", "text/markdown", note.Private)
		save("private-notes.txt", "text/plain", note.PrivateText)
	}
}

func (c *FixtureClient) CaptureFiles(ctx context.Context, sink *material.Capture, includePrivate bool) error {
	notes, err := c.ListNotesForSync(ctx)
	if err != nil {
		sink.ListingFailed()
		return err
	}
	return material.VisitRecordings(sink, notes, func(n NoteForSync) string { return n.Note.ID }, func(n NoteForSync) error {
		raw, err := fixtureio.Read(c.manifest.Dir, "note-"+n.Note.ID+".json", 1<<20)
		if err != nil {
			sink.ListingFailed()
			return errors.New("granola note fixture unavailable")
		}
		note, err := parseFileNote(raw, n.Note.ID, includePrivate)
		if err != nil || note.UpdatedAt != n.Note.UpdatedAt {
			sink.ListingFailed()
			return errors.New("granola note fixture changed")
		}
		captureText(sink, n.Note, note, includePrivate)
		for _, a := range note.Attachments {
			if a.Type != "photo" && a.Type != "screenshot" {
				sink.Skip(material.Unsupported)
				continue
			}
			captureAttachmentMetadata(sink, n.Note, a)
			data, err := fixtureio.Read(c.manifest.Dir, "image-"+n.Note.ID+"-"+a.ID+".b64", 16<<20)
			if err != nil {
				sink.Skip(material.Failed)
				continue
			}
			data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
			if err != nil {
				sink.Skip(material.Invalid)
				continue
			}
			captureImage(sink, n.Note, a, bytes.NewReader(data), int64(len(data)))
		}
		return ctx.Err()
	})
}
