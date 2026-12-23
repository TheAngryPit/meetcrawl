package otter

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/secret"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	"github.com/TheAngryPit/meetcrawl/internal/transcriptarchive"
)

// Adapter reads conversations visible to the authenticated Otter user.
type Adapter struct {
	DBPath, TokenRef, FixtureDir, CrawlerVersion string
	Secrets                                      secret.Provider
	HTTPClient                                   *http.Client
	nextRequest                                  time.Time
}

type page struct {
	Meta *struct {
		HasMore    *bool  `json:"has_more"`
		NextCursor string `json:"next_cursor"`
	} `json:"meta"`
	Data []conversation `json:"data"`
}

type conversation struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Title     string `json:"title"`
}

type statusError int

func (s statusError) Error() string { return fmt.Sprintf("otter request returned status %d", s) }

var errListSchema = errors.New("otter unsupported list schema")
var errDetailSchema = errors.New("otter unsupported conversation schema")

func (a *Adapter) list(ctx context.Context, token string, visit func(conversation) error) error {
	seenIDs, seenCursors := map[string]bool{}, map[string]bool{}
	cursor := ""
	for pageIndex := 0; ; pageIndex++ {
		if pageIndex >= 10000 {
			return errors.New("otter pagination limit exceeded")
		}
		q := url.Values{"include_shared": {"true"}, "limit": {"20"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		raw, err := a.read(ctx, token, "/conversations?"+q.Encode(), fmt.Sprintf("page-%d.json", pageIndex+1))
		if err != nil {
			return err
		}
		var p page
		if json.Unmarshal(raw, &p) != nil || p.Meta == nil || p.Meta.HasMore == nil || p.Data == nil {
			return errListSchema
		}
		if *p.Meta.HasMore && len(p.Data) == 0 {
			return errors.New("otter incomplete empty page")
		}
		for _, item := range p.Data {
			if !validID.MatchString(item.ID) || seenIDs[item.ID] {
				return errors.New("otter invalid or duplicate conversation id")
			}
			seenIDs[item.ID] = true
			if err := visit(item); err != nil {
				return err
			}
		}
		if !*p.Meta.HasMore {
			return nil
		}
		if p.Meta.NextCursor == "" || seenCursors[p.Meta.NextCursor] {
			return errors.New("otter invalid pagination cursor")
		}
		seenCursors[p.Meta.NextCursor] = true
		cursor = p.Meta.NextCursor
	}
}

type detail struct {
	Data *struct {
		ID            string `json:"id"`
		Relationships *struct {
			Transcript json.RawMessage `json:"transcript"`
		} `json:"relationships"`
	} `json:"data"`
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (Adapter) Kind() source.Kind { return source.KindOtter }

func (a Adapter) Sync(ctx context.Context) (source.SyncOutcome, error) {
	failed := func(code source.OutcomeCode, err error) (source.SyncOutcome, error) {
		return source.SyncOutcome{Code: code, Detail: err.Error()}, err
	}
	token, err := a.token(ctx)
	if err != nil {
		return failed(source.OutcomeFailed, err)
	}
	ctx, finish, err := history.BeginBackfill(ctx, a.DBPath, archive.Open)
	if err != nil {
		return failed(source.OutcomeFailed, err)
	}
	defer finish()
	var stored []history.StoredArtifact
	var listed, skipped int
	err = a.list(ctx, token, func(item conversation) error {
		id := item.ID
		listed++
		original, err := history.PendingTranscript(ctx, item, id)
		if err != nil {
			return err
		}
		if original == nil {
			body, err := a.read(ctx, token, "/conversations/"+url.PathEscape(id)+"?include=transcript", "conversation-"+id+".json")
			if err != nil {
				return err
			}
			var d detail
			if json.Unmarshal(body, &d) != nil || d.Data == nil || d.Data.ID != id || d.Data.Relationships == nil || len(d.Data.Relationships.Transcript) == 0 {
				return errDetailSchema
			}
			if string(d.Data.Relationships.Transcript) == "null" {
				skipped++
				return nil
			}
			var transcript struct {
				Content string `json:"content"`
			}
			if json.Unmarshal(d.Data.Relationships.Transcript, &transcript) != nil || strings.TrimSpace(transcript.Content) == "" {
				return errDetailSchema
			}
			original = []byte(transcript.Content)
		}
		revision := fmt.Sprintf("%x", sha256.Sum256(original))
		artifact := source.Artifact{Identity: source.Identity{Kind: a.Kind(), SourceID: id}, SourceRevision: revision, Fidelity: source.FidelityTranscript, Privacy: source.PrivacyPrivate, NormalizedText: strings.TrimSpace(string(original))}
		row := history.StoredArtifact{Artifact: artifact, Originals: []history.OriginalRecord{{SourceID: id, Revision: revision, ContentType: "text/plain", Bytes: original}}}
		if err := history.StageTranscript(ctx, item, row); err != nil {
			return err
		}
		stored = append(stored, row)
		return nil
	})
	if err != nil {
		if errors.Is(err, errListSchema) || errors.Is(err, errDetailSchema) {
			return failed(source.OutcomeUnsupportedSchema, err)
		}
		return failed(source.OutcomeFailed, err)
	}
	if len(stored) == 0 {
		return failed(source.OutcomeFailed, fmt.Errorf("otter found %d conversations and no transcripts", listed))
	}
	counts := source.CaptureCounts{Listed: listed, Captured: len(stored), NoTranscript: skipped}
	artifacts := make([]source.Artifact, 0, len(stored))
	for _, item := range stored {
		artifacts = append(artifacts, item.Artifact)
	}
	out := source.SyncOutcome{Code: source.OutcomeOK, Artifacts: artifacts, Capture: &counts, Detail: source.SkippedDetail(skipped, "conversations")}
	if err := out.Validate(); err != nil {
		return failed(source.OutcomeFailed, err)
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return failed(source.OutcomeFailed, err)
	}
	defer store.Close()
	version := a.CrawlerVersion
	if version == "" {
		version = "ottercrawl-dev"
	}
	if err := store.ReplaceArtifacts(ctx, stored, counts, version, time.Now()); err != nil {
		return failed(source.OutcomeFailed, err)
	}
	return out, nil
}

func (a *Adapter) read(ctx context.Context, token, endpoint, fixture string) ([]byte, error) {
	if a.FixtureDir != "" {
		body, err := fixtureio.Read(a.FixtureDir, fixture, 32<<20)
		if err != nil {
			return nil, errors.New("otter fixture unavailable")
		}
		return body, nil
	}
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if a.HTTPClient != nil {
		c := *a.HTTPClient
		c.CheckRedirect = client.CheckRedirect
		client = &c
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.otter.ai/v1"+endpoint, nil)
	if err != nil {
		return nil, errors.New("otter invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		if wait := time.Until(a.nextRequest); wait > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		a.nextRequest = time.Now().Add(time.Second / 10)
		resp, err = client.Do(req)
		if err != nil {
			return nil, errors.New("otter request failed")
		}
		if resp.StatusCode != http.StatusTooManyRequests || attempt == 2 {
			break
		}
		resp.Body.Close()
		delay := time.Second << attempt
		value := resp.Header.Get("Retry-After")
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
			delay = max(delay, time.Duration(seconds)*time.Second)
		} else if date, err := http.ParseTime(value); err == nil {
			delay = max(delay, time.Until(date))
		}
		a.nextRequest = time.Now().Add(delay)
		if delay > 30*time.Second {
			return nil, statusError(http.StatusTooManyRequests)
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20+1))
	if err != nil || len(body) > 32<<20 {
		return nil, errors.New("otter response unavailable or too large")
	}
	return body, nil
}

func (a Adapter) token(ctx context.Context) (string, error) {
	if strings.TrimSpace(a.DBPath) == "" || a.DBPath == ":memory:" || strings.HasPrefix(a.DBPath, "file:") {
		return "", errors.New("otter sync requires an archive filesystem path")
	}
	token := ""
	if a.FixtureDir == "" {
		if a.Secrets == nil || strings.TrimSpace(a.TokenRef) == "" {
			return "", errors.New("otter secret provider required")
		}
		var err error
		token, err = a.Secrets.Resolve(ctx, a.TokenRef)
		if err != nil || strings.TrimSpace(token) == "" {
			return "", errors.New("otter credential unavailable")
		}
	}
	return token, nil
}
