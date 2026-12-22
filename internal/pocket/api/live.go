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
	"strconv"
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
		return nil, fmt.Errorf("pocket api key is empty")
	}
	_ = ctx
	return &LiveClient{
		http:    &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		token:   token,
		baseURL: BaseURL,
	}, nil
}

func (c *LiveClient) ListMeetingsForSync(ctx context.Context) ([]MeetingForSync, error) {
	summaries, err := c.listRecordings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MeetingForSync, 0, len(summaries))
	for _, summary := range summaries {
		start, end, err := WindowFromSummary(summary)
		if err != nil {
			return nil, fmt.Errorf("recording %s window: %w", summary.ID, err)
		}
		out = append(out, MeetingForSync{
			Summary:  summary,
			Start:    start,
			End:      end,
			Revision: RevisionFromSummary(summary),
		})
	}
	return out, nil
}

func (c *LiveClient) TranscriptItems(ctx context.Context, meetingID string) ([]TranscriptItem, error) {
	meetingID = strings.TrimSpace(meetingID)
	if meetingID == "" {
		return nil, fmt.Errorf("recording id is required")
	}
	q := url.Values{}
	q.Set("include_transcript", "true")
	q.Set("include_summarizations", "false")
	path := "/public/recordings/" + url.PathEscape(meetingID) + "?" + q.Encode()
	raw, err := c.getRaw(ctx, path)
	if err != nil {
		if errors.Is(err, source.ErrHTTPNotFound) {
			return nil, nil
		}
		return nil, err
	}
	items, err := ParseTranscriptItems(raw)
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (c *LiveClient) listRecordings(ctx context.Context) ([]MeetingSummary, error) {
	var all []MeetingSummary
	page := 1
	const limit = 100
	seenIDs := map[string]bool{}
	for {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("limit", strconv.Itoa(limit))
		path := "/public/recordings?" + q.Encode()
		var resp listRecordingsResponse
		if err := c.getJSON(ctx, path, &resp); err != nil {
			return nil, err
		}
		if !resp.Success {
			return nil, fmt.Errorf("pocket list recordings: success=false")
		}
		if resp.Data == nil {
			return nil, fmt.Errorf("pocket missing list")
		}
		for _, recording := range resp.Data {
			key := fmt.Sprint(recording.ID)
			if seenIDs[key] {
				return nil, fmt.Errorf("pocket repeated identity")
			}
			seenIDs[key] = true
			if err := ValidateMeetingSummary(recording); err != nil {
				return nil, err
			}
			all = append(all, recording)
		}
		if resp.Pagination.Page != page || resp.Pagination.Limit <= 0 {
			return nil, fmt.Errorf("pocket invalid pagination")
		}
		if resp.Pagination.HasMore == nil {
			return nil, fmt.Errorf("pocket missing pagination state")
		}
		if !*resp.Pagination.HasMore {
			break
		}
		page++
		if page > 1000 {
			return nil, fmt.Errorf("pocket list recordings: pagination exceeded safety limit")
		}
	}
	return all, nil
}

func (c *LiveClient) getJSON(ctx context.Context, path string, out any) error {
	raw, err := c.getRaw(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("pocket decode: %w", err)
	}
	return nil
}

func (c *LiveClient) getRaw(ctx context.Context, path string) ([]byte, error) {
	reqURL := strings.TrimRight(c.baseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pocket request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, &AuthError{Status: resp.StatusCode}
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("pocket: %w", source.ErrHTTPNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("pocket: http %d", resp.StatusCode)
	}
	return raw, nil
}

type AuthError struct {
	Status int
}

func (e *AuthError) Error() string {
	if e == nil {
		return "pocket api auth failed"
	}
	return fmt.Sprintf("pocket api auth failed (http %d)", e.Status)
}
