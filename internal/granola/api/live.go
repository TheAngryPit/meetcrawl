package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type LiveClient struct {
	http    *http.Client
	token   string
	baseURL string
}

func NewLive(ctx context.Context, token string) (*LiveClient, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("granola api key is empty")
	}
	_ = ctx
	return &LiveClient{
		http:    &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		token:   token,
		baseURL: BaseURL,
	}, nil
}

func (c *LiveClient) ListNotesForSync(ctx context.Context) ([]NoteForSync, error) {
	summaries, err := c.listNotes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]NoteForSync, 0, len(summaries))
	for _, summary := range summaries {
		detail, err := c.getNote(ctx, summary.ID)
		if err != nil {
			return nil, err
		}
		start, end, err := WindowFromDetail(detail)
		if err != nil {
			return nil, fmt.Errorf("note %q window: %w", summary.ID, err)
		}
		out = append(out, NoteForSync{
			Note:            summary,
			CalendarEventID: CalendarEventIDFromDetail(detail),
			Start:           start,
			End:             end,
		})
	}
	return out, nil
}

func (c *LiveClient) listNotes(ctx context.Context) ([]NoteSummary, error) {
	var all []NoteSummary
	cursor := ""
	seen := map[string]bool{}
	byID := map[string]NoteSummary{}
	for {
		q := url.Values{}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		q.Set("page_size", "30")
		path := "/v1/notes"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		var resp ListNotesResponse
		if err := c.getJSON(ctx, path, &resp); err != nil {
			return nil, err
		}
		if resp.Notes == nil {
			return nil, errors.New("granola missing notes list")
		}
		for _, note := range resp.Notes {
			if err := ValidateNoteSummary(note); err != nil {
				return nil, err
			}
			if previous, ok := byID[note.ID]; ok {
				if previous != note {
					return nil, errors.New("granola note changed during listing")
				}
				continue
			}
			byID[note.ID] = note
			all = append(all, note)
		}
		next, err := nextPage(resp.HasMore, resp.Cursor, seen)
		if err != nil {
			return nil, err
		}
		if next == "" {
			break
		}
		cursor = next
	}
	return all, nil
}

func nextPage(more *bool, cursor *string, seen map[string]bool) (string, error) {
	if more == nil {
		return "", errors.New("granola missing pagination state")
	}
	if !*more {
		return "", nil
	}
	if cursor == nil || strings.TrimSpace(*cursor) == "" || seen[*cursor] {
		return "", errors.New("granola invalid pagination cursor")
	}
	seen[*cursor] = true
	return *cursor, nil
}

func (c *LiveClient) getNote(ctx context.Context, noteID string) (NoteDetail, error) {
	noteID = strings.TrimSpace(noteID)
	var detail NoteDetail
	if err := c.getJSON(ctx, "/v1/notes/"+url.PathEscape(noteID), &detail); err != nil {
		return NoteDetail{}, err
	}
	if detail.ID != noteID {
		return NoteDetail{}, errors.New("granola mismatched note identity")
	}
	return detail, nil
}

func (c *LiveClient) TranscriptItems(ctx context.Context, noteID string) ([]TranscriptItem, error) {
	noteID = strings.TrimSpace(noteID)
	if noteID == "" {
		return nil, fmt.Errorf("note id is required")
	}
	var all []TranscriptItem
	cursor := ""
	seen := map[string]bool{}
	for {
		q := url.Values{}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		q.Set("page_size", "100")
		path := fmt.Sprintf("/v1/notes/%s/transcript", url.PathEscape(noteID))
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		var page TranscriptPage
		if err := c.getJSON(ctx, path, &page); err != nil {
			if cursor == "" && errors.Is(err, source.ErrHTTPNotFound) {
				return nil, nil
			}
			return nil, err
		}
		if page.Transcript == nil {
			return nil, errors.New("granola missing transcript list")
		}
		for _, item := range page.Transcript {
			raw, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}
			parsed, err := parseTranscriptItem(raw)
			if err != nil {
				return nil, fmt.Errorf("transcript item[%d]: %w", len(all), err)
			}
			all = append(all, parsed)
		}
		next, err := nextPage(page.HasMore, page.Cursor, seen)
		if err != nil {
			return nil, err
		}
		if next == "" {
			break
		}
		cursor = next
	}
	return all, nil
}

func (c *LiveClient) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return errors.New("granola request failed")
	}
	c.applyHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("granola request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (32<<20)+1))
	if err != nil {
		return errors.New("granola request failed")
	}
	if len(raw) > 32<<20 {
		return errors.New("granola response too large")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return &AuthError{Status: resp.StatusCode}
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("granola: %w", source.ErrHTTPNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("granola: http %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("granola invalid response")
	}
	return nil
}

func (c *LiveClient) applyHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.token)
}

type AuthError struct {
	Status int
}

func (e *AuthError) Error() string {
	if e == nil {
		return "granola api auth failed"
	}
	return fmt.Sprintf("granola api auth failed (http %d)", e.Status)
}
