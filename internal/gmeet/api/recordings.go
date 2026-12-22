package api

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/material"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

func (c *LiveClient) CaptureFiles(ctx context.Context, roots []string, includePDF bool, sink *material.Capture) error {
	var files []*drive.File
	err := c.walk(ctx, roots, "size,sha256Checksum,capabilities(canDownload)", func(f *drive.File, _ string) {
		if f.MimeType == "video/mp4" || (includePDF && f.MimeType == "application/pdf") {
			files = append(files, f)
		} else {
			sink.Skip(material.Unsupported)
		}
	})
	if err != nil {
		sink.ListingFailed()
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if captureErr := c.captureFile(ctx, f, sink); captureErr != nil && err == nil {
			err = captureErr
		}
	}
	return err
}

func (c *LiveClient) captureFile(ctx context.Context, f *drive.File, sink *material.Capture) error {
	if f.Capabilities == nil || !f.Capabilities.CanDownload {
		sink.Skip(material.DownloadDenied)
		return nil
	}
	if f.Size < 12 || f.Size > material.MaxSize || f.Version <= 0 {
		sink.Skip(material.Invalid)
		return nil
	}
	name := f.Name
	if name == "." || name == ".." || strings.ContainsAny(name, "/\\\r\n\x00") {
		name = ""
	}
	kind := "recording"
	if f.MimeType == "application/pdf" {
		kind = "attachment"
	}
	file := material.File{SourceID: f.Id, AssetID: kind, Revision: fmt.Sprint(f.Version), Name: name,
		Kind: kind, ContentType: f.MimeType, Size: f.Size, SHA256: strings.ToLower(f.Sha256Checksum)}
	if reused, err := sink.Reuse(file); err != nil || reused {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	res, err := c.drive.Files.Get(f.Id).Context(ctx).Download()
	if err != nil {
		var apiErr *googleapi.Error
		if errors.As(err, &apiErr) {
			switch apiErr.Code {
			case http.StatusForbidden:
				if len(apiErr.Errors) == 1 && apiErr.Errors[0].Reason == "insufficientFilePermissions" {
					sink.Skip(material.DownloadDenied)
					return nil
				}
			case http.StatusNotFound:
				sink.Skip(material.Missing)
				return nil
			}
		}
		sink.Skip(material.Failed)
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" || res.ContentLength >= 0 && res.ContentLength != f.Size {
		sink.Skip(material.Invalid)
		return nil
	}
	body := bufio.NewReader(res.Body)
	header, err := body.Peek(12)
	if err != nil || (kind == "recording" && string(header[4:8]) != "ftyp") {
		sink.Skip(material.Invalid)
		return nil
	}
	var reader io.Reader = body
	if f.Sha256Checksum == "" {
		reader = &versionReader{Reader: body, check: func() error {
			latest, err := c.drive.Files.Get(f.Id).Fields("version").Context(ctx).Do()
			if err != nil || latest.Version != f.Version {
				return errors.New("drive: revision changed during download")
			}
			return nil
		}}
	}
	return sink.Add(file, reader)
}

type versionReader struct {
	io.Reader
	check func() error
	done  bool
}

func (r *versionReader) Read(p []byte) (int, error) {
	n, e := r.Reader.Read(p)
	if e == io.EOF && !r.done {
		r.done = true
		if err := r.check(); err != nil {
			return n, err
		}
	}
	return n, e
}
