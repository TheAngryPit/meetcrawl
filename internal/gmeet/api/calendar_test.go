package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	calendarapi "google.golang.org/api/calendar/v3"
	"google.golang.org/api/option"
)

type calendarResponse string

func (body calendarResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.Contains(req.URL.Query().Get("fields"), "originalStartTime") {
		return nil, fmt.Errorf("calendar fields omitted originalStartTime")
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
		Request:    req,
	}, nil
}

func TestListCalendarEventsPreservesOriginalStartTime(t *testing.T) {
	const body = `{"items":[
		{"id":"moved-datetime","iCalUID":"series-1","start":{"dateTime":"2026-02-08T11:00:00Z"},"originalStartTime":{"dateTime":"2026-02-01T10:00:00Z"}},
		{"id":"moved-date","iCalUID":"series-2","start":{"date":"2026-02-09"},"originalStartTime":{"date":"2026-02-02"}},
		{"id":"single","iCalUID":"series-3","start":{"dateTime":"2026-02-10T12:00:00Z"}}
	]}`
	events := listCalendarEvents(t, body)
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3", len(events))
	}
	wantScheduled := time.Date(2026, 2, 8, 11, 0, 0, 0, time.UTC)
	wantOriginal := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	if !events[0].Start.Equal(wantScheduled) || !events[0].OriginalStart.Equal(wantOriginal) {
		t.Fatalf("moved datetime = start %s original %s, want %s and %s", events[0].Start, events[0].OriginalStart, wantScheduled, wantOriginal)
	}
	if !events[1].OriginalStart.Equal(time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("moved all-day original start = %s", events[1].OriginalStart)
	}
	if !events[2].OriginalStart.IsZero() {
		t.Fatalf("missing original start = %s, want zero", events[2].OriginalStart)
	}
}

func TestListCalendarEventsRejectsMalformedOriginalStartTime(t *testing.T) {
	_, err := listCalendarEventsResult(t, `{"items":[{"id":"bad","start":{"dateTime":"2026-02-08T11:00:00Z"},"originalStartTime":{"dateTime":"not-a-time"}}]}`)
	if err == nil {
		t.Fatal("ListCalendarEvents() error = nil, want malformed originalStartTime error")
	}
}

func listCalendarEvents(t *testing.T, body string) []CalendarEvent {
	t.Helper()
	events, err := listCalendarEventsResult(t, body)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func listCalendarEventsResult(t *testing.T, body string) ([]CalendarEvent, error) {
	t.Helper()
	service, err := calendarapi.NewService(t.Context(), option.WithHTTPClient(&http.Client{Transport: calendarResponse(body)}), option.WithEndpoint("https://calendar.test/"))
	if err != nil {
		t.Fatal(err)
	}
	return (&LiveClient{calendar: service}).ListCalendarEvents(context.Background())
}
