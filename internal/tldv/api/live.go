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

const apiPrefix = "/v1alpha1"

type LiveClient struct {
	http    *http.Client
	token   string
	baseURL string
}

func NewLive(ctx context.Context, token string) (*LiveClient, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("tldv api key is empty")
	}
	_ = ctx
	return &LiveClient{
		http:    &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		token:   token,
		baseURL: BaseURL,
	}, nil
}

func (c *LiveClient) ListMeetingsForSync(ctx context.Context) ([]MeetingForSync, error) {
	summaries, err := c.listMeetings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MeetingForSync, 0, len(summaries))
	for _, summary := range summaries {
		start, end, err := WindowFromSummary(summary)
		if err != nil {
			return nil, fmt.Errorf("meeting %s window: %w", summary.ID, err)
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
		return nil, fmt.Errorf("meeting id is required")
	}
	path := apiPrefix + "/meetings/" + url.PathEscape(meetingID) + "/transcript"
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

func (c *LiveClient) listMeetings(ctx context.Context) ([]MeetingSummary, error) {
	var all []MeetingSummary
	err := c.walkMeetings(ctx, func(m MeetingSummary) error {
		if err := ValidateMeetingSummary(m); err != nil {
			return err
		}
		all = append(all, m)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return all, nil
}

func (c *LiveClient) walkMeetings(ctx context.Context, visit func(MeetingSummary) error) error {
	seen := map[string]MeetingSummary{}
	var walk func(time.Time, time.Time, bool, int) (map[string]bool, error)
	walk = func(from, to time.Time, bounded bool, depth int) (map[string]bool, error) {
		if depth > 40 || ctx.Err() != nil {
			return nil, errors.New("tldv date refinement failed")
		}
		var first MeetingListResponse
		q := url.Values{"page": {"1"}, "limit": {"100"}}
		if bounded {
			q.Set("from", from.Format(time.RFC3339))
			q.Set("to", to.Format(time.RFC3339))
		}
		if err := c.getJSON(ctx, apiPrefix+"/meetings?"+q.Encode(), &first); err != nil {
			return nil, err
		}
		if first.Results == nil || first.Page != 1 || first.Pages < 0 || first.Pages == 0 && (first.Total != 0 || len(first.Results) != 0) || first.Total < 0 || len(first.Results) > 100 {
			return nil, errors.New("tldv incomplete listing")
		}
		if first.Total >= 10000 {
			if !bounded {
				from = time.Unix(0, 0).UTC()
				to = time.Now().UTC().Truncate(time.Second).Add(24 * time.Hour)
			}
			mid := from.Add(to.Sub(from) / 2).Truncate(time.Second)
			if !mid.After(from) || !mid.Before(to) {
				return nil, errors.New("tldv date refinement cannot progress")
			}
			left, err := walk(from, mid, true, depth+1)
			if err != nil {
				return nil, err
			}
			right, err := walk(mid, to, true, depth+1)
			if err != nil {
				return nil, err
			}
			for id := range right {
				left[id] = true
			}
			if len(left) != first.Total {
				return nil, errors.New("tldv date ranges do not reconcile")
			}
			for _, m := range first.Results {
				if !left[m.ID] || seen[m.ID] != m {
					return nil, errors.New("tldv date refinement lost a listed meeting")
				}
			}
			return left, nil
		}
		local := map[string]bool{}
		for page := 1; page <= first.Pages; page++ {
			resp := first
			if page > 1 {
				resp = MeetingListResponse{}
				q.Set("page", strconv.Itoa(page))
				if err := c.getJSON(ctx, apiPrefix+"/meetings?"+q.Encode(), &resp); err != nil {
					return nil, errors.New("tldv listing failed")
				}
			}
			if resp.Results == nil || resp.Page != page || resp.Pages != first.Pages || resp.Total != first.Total || len(resp.Results) > 100 || (page < first.Pages && len(resp.Results) == 0) || len(local)+len(resp.Results) > first.Total {
				return nil, errors.New("tldv incomplete listing")
			}
			for _, m := range resp.Results {
				if strings.TrimSpace(m.ID) == "" || len(m.ID) > 200 || strings.ContainsAny(m.ID, "/\\?#\r\n\x00") || m.ID == "." || m.ID == ".." || local[m.ID] {
					return nil, errors.New("tldv invalid or repeated identity")
				}
				local[m.ID] = true
				if previous, ok := seen[m.ID]; ok {
					if previous != m {
						return nil, errors.New("tldv conflicting boundary identity")
					}
					continue
				}
				seen[m.ID] = m
				if err := visit(m); err != nil {
					return nil, err
				}
			}
		}
		if len(local) != first.Total {
			return nil, errors.New("tldv incomplete listing")
		}
		return local, nil
	}
	_, err := walk(time.Time{}, time.Time{}, false, 0)
	return err
}

func (c *LiveClient) getJSON(ctx context.Context, path string, out any) error {
	raw, err := c.getRaw(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("tldv %s decode: %w", path, err)
	}
	return nil
}

func (c *LiveClient) getRaw(ctx context.Context, path string) ([]byte, error) {
	reqURL := strings.TrimRight(c.baseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("tldv %s: %w", path, source.ErrHTTPNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("tldv %s: http %d", path, resp.StatusCode)
	}
	return raw, nil
}

type AuthError struct {
	Status int
}

func (e *AuthError) Error() string {
	if e == nil {
		return "tldv api auth failed"
	}
	return fmt.Sprintf("tldv api auth failed (http %d)", e.Status)
}
