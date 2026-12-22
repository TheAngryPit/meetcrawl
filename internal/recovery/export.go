package recovery

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	ck "github.com/openclaw/crawlkit/backup"
)

type exportEntry struct {
	File           string `json:"file"`
	SHA256         string `json:"sha256"`
	SourceID       string `json:"source_id"`
	SourceRevision string `json:"source_revision"`
	Name           string `json:"name"`
	ContentType    string `json:"content_type"`
	AssetID        string `json:"asset_id"`
	Kind           string `json:"kind"`
	Size           int64  `json:"size"`
}

const exportManifest = "manifest.json"
const pendingExportManifest = ".manifest-pending"

// Export copies verified originals and recovered files from one quiescent archive.
// The manifest is the completion marker for the private destination.
func Export(ctx context.Context, archive, out string) (count int, resultErr error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	parent, name, err := openExportParent(out)
	if err != nil {
		return 0, errors.New("export destination needs an existing parent directory without symbolic links")
	}
	defer parent.Close()

	if err := parent.Mkdir(name, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, errors.New("export destination already exists")
		}
		return 0, errors.New("could not create private export directory")
	}
	output, identity, err := openExportChild(parent, name)
	if err != nil {
		if exportStillAt(parent, name, identity) {
			_ = parent.Remove(name)
		}
		return 0, errors.New("could not open private export directory")
	}
	defer output.Close()

	entries := make([]exportEntry, 0)
	var created []string
	defer func() {
		if resultErr == nil {
			return
		}
		var failed bool
		for i := len(created) - 1; i >= 0; i-- {
			if err := output.Remove(created[i]); err != nil && !errors.Is(err, os.ErrNotExist) {
				failed = true
			}
		}
		if exportStillAt(parent, name, identity) && parent.Remove(name) != nil {
			failed = true
		}
		if failed {
			resultErr = errors.Join(resultErr, errors.New("could not remove incomplete export"))
		}
	}()

	if err := output.Chmod(".", 0700); err != nil {
		return 0, errors.New("could not set private export directory permissions")
	}
	writeFile := func(name string, data io.Reader, expected int64) (err error) {
		f, err := output.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		created = append(created, name)
		defer func() { err = errors.Join(err, f.Close()) }()
		if err := f.Chmod(0600); err != nil {
			return err
		}
		n, err := io.Copy(f, data)
		if err == nil && n != expected {
			return errors.New("export size mismatch")
		}
		return err
	}

	visit := func(f material.File, data io.Reader) error {
		prefix := "file"
		if f.Kind == "original" {
			prefix = "original"
		}
		path := fmt.Sprintf("%s-%02d%s", prefix, len(entries)+1, exportExtension(f.ContentType))
		if err := writeFile(path, data, f.Size); err != nil {
			return err
		}
		entries = append(entries, exportEntry{
			File: path, SHA256: f.SHA256, SourceID: f.SourceID, SourceRevision: f.Revision,
			Name: f.Name, ContentType: f.ContentType, AssetID: f.AssetID, Kind: f.Kind, Size: f.Size,
		})
		return nil
	}

	state := inspectCoverageDatabase(archive, func(db *sql.DB) (string, error) {
		tables, err := coverageTables(ctx, db)
		if err != nil || !tables["artifacts"] {
			return coverageUnreadable, err
		}
		if err := history.VerifyInventory(ctx, db); err != nil {
			return coverageUnreadable, err
		}
		if tables["originals"] {
			if err := exportOriginals(ctx, db, visit); err != nil {
				return coverageUnreadable, err
			}
		}
		return coverageReady, material.Each(ctx, db, visit)
	})
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if state != coverageReady {
		return 0, fmt.Errorf("could not verify archive for export (%s)", state)
	}
	if len(entries) == 0 {
		return 0, errors.New("no preserved originals or files to export")
	}
	if !exportStillAt(parent, name, identity) {
		return 0, errors.New("export destination changed during export")
	}

	manifest, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return 0, errors.New("could not encode export manifest")
	}
	if err := writeFile(pendingExportManifest, bytes.NewReader(manifest), int64(len(manifest))); err != nil {
		return 0, errors.New("could not write export manifest")
	}
	if err := output.Link(pendingExportManifest, exportManifest); err != nil {
		return 0, errors.New("could not publish export manifest")
	}
	created = append(created, exportManifest)
	if err := output.Remove(pendingExportManifest); err != nil {
		return 0, errors.New("could not finish export manifest")
	}
	return len(entries), nil
}

func exportOriginals(ctx context.Context, db *sql.DB, visit func(material.File, io.Reader) error) error {
	rows, err := db.QueryContext(ctx, `
select source_id, source_revision, content_type, content_hash, length(content), typeof(content), content
from originals
order by source_id, source_revision, content_hash`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		f := material.File{Kind: "original"}
		var payload sql.RawBytes
		var storage string
		if err := rows.Scan(&f.SourceID, &f.Revision, &f.ContentType, &f.SHA256, &f.Size, &storage, &payload); err != nil {
			return err
		}
		if storage != "blob" || f.Size <= 0 || f.Size != int64(len(payload)) || ck.SHA256Hex(payload) != f.SHA256 {
			return errors.New("invalid archived original")
		}
		if err := visit(f, bytes.NewReader(payload)); err != nil {
			return err
		}
	}
	return rows.Err()
}

func openExportParent(path string) (*os.Root, string, error) {
	if path == "" {
		return nil, "", os.ErrInvalid
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	volume := filepath.VolumeName(absolute) + string(filepath.Separator)
	if absolute == volume {
		return nil, "", os.ErrInvalid
	}
	root, err := os.OpenRoot(volume)
	if err != nil {
		return nil, "", err
	}
	relative := strings.TrimPrefix(absolute, volume)
	parts := strings.Split(relative, string(filepath.Separator))
	for _, part := range parts[:len(parts)-1] {
		child, _, err := openExportChild(root, part)
		_ = root.Close()
		if err != nil {
			return nil, "", err
		}
		root = child
	}
	return root, parts[len(parts)-1], nil
}

func openExportChild(parent *os.Root, name string) (*os.Root, os.FileInfo, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.IsDir() {
		return nil, nil, os.ErrInvalid
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, before, err
	}
	after, err := child.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		_ = child.Close()
		return nil, before, os.ErrInvalid
	}
	return child, before, nil
}

func exportStillAt(parent *os.Root, name string, identity os.FileInfo) bool {
	current, err := parent.Lstat(name)
	return identity != nil && err == nil && os.SameFile(identity, current)
}

func exportExtension(contentType string) string {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	switch mediaType {
	case "text/plain":
		return ".txt"
	case "text/markdown":
		return ".md"
	case "text/vtt":
		return ".vtt"
	case "application/x-subrip":
		return ".srt"
	case "application/json":
		return ".json"
	case "application/pdf":
		return ".pdf"
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4":
		return ".m4a"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/ogg":
		return ".ogg"
	case "audio/flac":
		return ".flac"
	case "video/quicktime":
		return ".mov"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".bin"
	}
}
