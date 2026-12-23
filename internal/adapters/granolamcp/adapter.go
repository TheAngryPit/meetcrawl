package granolamcp

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	reader "github.com/TheAngryPit/meetcrawl/internal/granolamcp"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	archive "github.com/TheAngryPit/meetcrawl/internal/transcriptarchive"
)

type Adapter struct {
	DBPath, CrawlerVersion string
	read                   func(context.Context) ([]reader.Meeting, error)
}

func (Adapter) Kind() source.Kind { return source.KindGranolaMCP }

func (a Adapter) Sync(ctx context.Context) (source.SyncOutcome, error) {
	fail := func(err error) (source.SyncOutcome, error) {
		return source.SyncOutcome{Code: source.OutcomeFailed, Detail: err.Error()}, err
	}
	read := a.read
	if read == nil {
		read = reader.Read
	}
	meetings, err := read(ctx)
	if err != nil {
		if errors.Is(err, reader.ErrIncomplete) {
			return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema, Detail: reader.ErrIncomplete.Error()}, reader.ErrIncomplete
		}
		if errors.Is(err, reader.ErrUnavailable) {
			return fail(reader.ErrUnavailable)
		}
		return fail(errors.New("granola MCP read failed"))
	}
	if len(meetings) == 0 {
		return fail(errors.New("granola MCP returned no meetings"))
	}
	existing, err := transcriptIDs(ctx, a.DBPath)
	if err != nil {
		return fail(err)
	}
	counts := source.CaptureCounts{Listed: len(meetings)}
	rows := make([]history.StoredArtifact, 0, len(meetings))
	out := source.SyncOutcome{Code: source.OutcomeOK, Capture: &counts}
	seen := map[string]bool{}

	for _, m := range meetings {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if strings.TrimSpace(m.ID) == "" || strings.ContainsAny(m.ID, "\x00\r\n") || seen[m.ID] || !utf8.ValidString(m.Title) || !utf8.ValidString(m.Summary) || !utf8.ValidString(m.Transcript) || strings.ContainsRune(m.Title+m.Summary+m.Transcript, 0) {
			return fail(errors.New("invalid granola MCP meeting"))
		}
		seen[m.ID] = true
		if m.Pending {
			return fail(errors.New("granola MCP transcripts are pending; retry required"))
		}
		if strings.TrimSpace(m.Transcript) == "" && existing[m.ID] {
			counts.NoTranscript++
			continue
		}
		text := strings.TrimSpace(m.Summary)
		fidelity := source.FidelitySummary
		if transcript := strings.TrimSpace(m.Transcript); transcript != "" {
			fidelity = source.FidelityTranscript
			if text != "" {
				text += "\n\n"
			}
			text += transcript
		}
		if text == "" {
			counts.NoTranscript++
			continue
		}
		if title := strings.TrimSpace(m.Title); title != "" {
			text = title + "\n\n" + text
		}
		raw, err := json.Marshal(struct {
			ID         string    `json:"id"`
			Title      string    `json:"title,omitempty"`
			Summary    string    `json:"summary,omitempty"`
			Transcript string    `json:"transcript,omitempty"`
			Start      time.Time `json:"start"`
		}{m.ID, m.Title, m.Summary, m.Transcript, m.Start})
		if err != nil {
			return fail(errors.New("invalid granola MCP projection"))
		}
		rev := fmt.Sprintf("%x", sha256.Sum256(raw))
		artifact := source.Artifact{Identity: source.Identity{Kind: a.Kind(), SourceID: m.ID}, SourceRevision: rev, Fidelity: fidelity, Privacy: source.PrivacyPrivate, NormalizedText: text, Window: source.Window{Start: m.Start}}
		rows = append(rows, history.StoredArtifact{Artifact: artifact, Originals: []history.OriginalRecord{{SourceID: m.ID, Revision: rev, ContentType: "application/json", Bytes: raw}}})
		out.Artifacts = append(out.Artifacts, artifact)
	}
	counts.Captured = len(rows)
	if len(rows) == 0 {
		return fail(errors.New("granola MCP returned no new readable meetings"))
	}
	if err = out.Validate(); err != nil {
		return fail(err)
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	version := a.CrawlerVersion
	if version == "" {
		version = "granola-mcp-dev"
	}
	if err = store.ReplaceArtifacts(ctx, rows, counts, version, time.Now()); err != nil {
		return fail(err)
	}
	out.Detail = source.SkippedDetail(counts.NoTranscript, "meetings")
	return out, nil
}

func transcriptIDs(ctx context.Context, path string) (map[string]bool, error) {
	result := map[string]bool{}
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("invalid granola MCP archive path")
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return result, nil
	} else if err != nil {
		return nil, errors.New("cannot inspect granola MCP archive")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, errors.New("invalid granola MCP archive path")
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, errors.New("cannot inspect granola MCP archive")
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "select source_id from artifacts where fidelity = ?", source.FidelityTranscript.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result[id] = true
	}
	return result, rows.Err()
}
