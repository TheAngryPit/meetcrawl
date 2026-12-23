package imports

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/localfiles"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	"github.com/TheAngryPit/meetcrawl/internal/transcriptarchive"
)

type Adapter struct {
	Provider                          source.Kind
	DBPath, SourceDir, CrawlerVersion string
}

func (a Adapter) Kind() source.Kind { return a.Provider }

func (a Adapter) Sync(ctx context.Context) (source.SyncOutcome, error) {
	fail := func(err error) (source.SyncOutcome, error) {
		return source.SyncOutcome{Code: source.OutcomeFailed, Detail: err.Error()}, err
	}
	info, err := os.Lstat(filepath.Clean(a.SourceDir))
	if a.SourceDir == "" || err != nil || !info.IsDir() {
		return fail(errors.New("select an export folder with --source-dir"))
	}
	root, err := os.OpenRoot(filepath.Clean(a.SourceDir))
	if err != nil {
		return fail(errFile)
	}
	defer root.Close()
	original, err := root.Stat(".")
	if err != nil || !os.SameFile(info, original) {
		return fail(errFile)
	}
	var records []record
	switch a.Provider {
	case source.KindOpenClaw:
		records, err = readOpenClaw(ctx, root)
	case source.KindChatGPTMeetings:
		records, err = readChatGPT(ctx, root)
	case source.KindForesight:
		records, err = readForesight(ctx, root)
	default:
		return fail(errors.New("unknown export format"))
	}
	if err != nil || len(records) == 0 {
		return fail(errors.New("incomplete, invalid or empty meeting export"))
	}
	var entries []os.FileInfo
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return errFile
		}
		if !d.IsDir() {
			stat, err := d.Info()
			if err != nil || !stat.Mode().IsRegular() {
				return errFile
			}
			entries = append(entries, stat)
		}
		return ctx.Err()
	})
	if err != nil {
		return fail(errFile)
	}
	if err := localfiles.CheckFileArchive(localfiles.Paths{DBPath: a.DBPath}, a.SourceDir, info, entries); err != nil {
		return fail(err)
	}
	current, err := os.Lstat(filepath.Clean(a.SourceDir))
	if err != nil || !os.SameFile(info, current) || !current.ModTime().Equal(info.ModTime()) {
		return fail(errFile)
	}
	counts := source.CaptureCounts{Listed: len(records)}
	out := source.SyncOutcome{Code: source.OutcomeOK, Capture: &counts}
	rows := make([]history.StoredArtifact, 0, len(records))
	seen := map[string]bool{}
	for _, r := range records {
		if seen[r.id] || strings.ContainsAny(r.id, "\r\n\x00") || !utf8.ValidString(r.text) || strings.ContainsRune(r.text, 0) {
			return fail(errFile)
		}
		seen[r.id] = true
		if strings.TrimSpace(r.text) == "" {
			counts.NoTranscript++
			continue
		}
		fidelity := source.FidelityNotes
		if r.transcript {
			fidelity = source.FidelityTranscript
		}
		text := strings.TrimSpace(r.text)
		if title := strings.TrimSpace(r.title); title != "" {
			text = title + "\n\n" + text
		}
		rev := fmt.Sprintf("%x", sha256.Sum256(r.raw))
		art := source.Artifact{Identity: source.Identity{Kind: a.Provider, SourceID: r.id}, SourceRevision: rev, Fidelity: fidelity, Privacy: source.PrivacyPrivate, NormalizedText: text}
		rows = append(rows, history.StoredArtifact{Artifact: art, Originals: []history.OriginalRecord{{SourceID: r.id, Revision: rev, ContentType: r.mime, Bytes: r.raw}}})
		out.Artifacts = append(out.Artifacts, art)
	}
	counts.Captured = len(rows)
	out.Detail = source.SkippedDetail(counts.NoTranscript, "meetings")
	if err := out.Validate(); err != nil {
		return fail(err)
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	if err = store.ReplaceArtifacts(ctx, rows, counts, a.CrawlerVersion, time.Now()); err != nil {
		return fail(err)
	}
	return out, nil
}

func readForesight(ctx context.Context, root *os.Root) ([]record, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var records []record
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if name == ".DS_Store" {
			continue
		}
		if !utf8.ValidString(name) || !strings.EqualFold(filepath.Ext(name), ".md") {
			return nil, errFile
		}
		data, err := readFile(root, name)
		if err != nil || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" {
			return nil, errFile
		}
		records = append(records, record{id: fmt.Sprintf("%x", sha256.Sum256([]byte(name))), text: string(data), mime: "text/markdown", raw: data})
	}
	return records, nil
}
