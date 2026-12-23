package granolamcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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
	var out source.SyncOutcome
	var writeErr error
	persist := func(rows []reader.Meeting) error {
		out, writeErr = a.store(ctx, rows)
		return writeErr
	}
	var err error
	if a.read != nil {
		var rows []reader.Meeting
		rows, err = a.read(ctx)
		if err == nil {
			err = persist(rows)
		}
	} else {
		err = reader.Read(ctx, persist)
	}
	if writeErr != nil {
		return out, writeErr
	}
	if err != nil {
		if errors.Is(err, reader.ErrIncomplete) {
			return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema, Detail: reader.ErrIncomplete.Error()}, reader.ErrIncomplete
		}
		if errors.Is(err, reader.ErrUnavailable) {
			return fail(reader.ErrUnavailable)
		}
		if errors.Is(err, reader.ErrQuota) {
			return fail(err)
		}
		return fail(errors.New("granola MCP read failed"))
	}
	return out, nil
}

func (a Adapter) store(ctx context.Context, meetings []reader.Meeting) (source.SyncOutcome, error) {
	fail := func(err error) (source.SyncOutcome, error) {
		return source.SyncOutcome{Code: source.OutcomeFailed, Detail: err.Error()}, err
	}
	if len(meetings) == 0 {
		return fail(errors.New("granola MCP returned no meetings"))
	}
	counts := source.CaptureCounts{Listed: len(meetings)}
	rows := make([]history.StoredArtifact, 0, len(meetings))
	out := source.SyncOutcome{Code: source.OutcomeOK, Capture: &counts}
	seen := map[string]bool{}
	for _, m := range meetings {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if strings.TrimSpace(m.ID) == "" || strings.ContainsAny(m.ID, "\x00\r\n") || seen[m.ID] || !utf8.ValidString(m.Title) || !utf8.ValidString(m.Summary) || strings.ContainsRune(m.Title+m.Summary, 0) {
			return fail(errors.New("invalid granola MCP meeting"))
		}
		seen[m.ID] = true
		text := strings.TrimSpace(m.Summary)
		if text == "" {
			counts.Empty++
			continue
		}
		if title := strings.TrimSpace(m.Title); title != "" {
			text = title + "\n\n" + text
		}
		raw, err := json.Marshal(struct {
			ID      string    `json:"id"`
			Title   string    `json:"title,omitempty"`
			Summary string    `json:"summary"`
			Start   time.Time `json:"start"`
		}{m.ID, m.Title, m.Summary, m.Start})
		if err != nil {
			return fail(errors.New("invalid granola MCP projection"))
		}
		rev := fmt.Sprintf("%x", sha256.Sum256(raw))
		artifact := source.Artifact{Identity: source.Identity{Kind: a.Kind(), SourceID: m.ID}, SourceRevision: rev, Fidelity: source.FidelitySummary, Privacy: source.PrivacyPrivate, NormalizedText: text, Window: source.Window{Start: m.Start}}
		rows = append(rows, history.StoredArtifact{Artifact: artifact, Originals: []history.OriginalRecord{{SourceID: m.ID, Revision: rev, ContentType: "application/json", Bytes: raw}}})
		out.Artifacts = append(out.Artifacts, artifact)
	}
	counts.Captured = len(rows)
	if len(rows) == 0 {
		return fail(errors.New("granola MCP returned no readable summaries"))
	}
	if err := out.Validate(); err != nil {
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
	prefix := meetings[0].ID[:strings.LastIndex(meetings[0].ID, ":")+1]
	if !strings.HasPrefix(prefix, "mcp:") {
		return fail(errors.New("invalid MCP archive identity"))
	}
	if err = store.ReplaceScopedArtifacts(ctx, rows, counts, version, time.Now(), prefix); err != nil {
		return fail(err)
	}
	out.Detail = source.SkippedDetail(counts.Empty, "meetings")
	return out, nil
}
