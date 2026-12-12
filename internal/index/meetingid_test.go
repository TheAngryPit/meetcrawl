package index_test

import (
	"strings"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/calendar/enrich"
	"github.com/TheAngryPit/meetcrawl/internal/index"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func TestAdhocMeetingIDPrefix(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindGMeetGemini,
		SourceID:    "gdrive-adhoc-001",
		WindowStart: time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC),
	}
	ids, err := index.AssignMeetingIDs([]crawler.Row{row})
	if err != nil {
		t.Fatalf("AssignMeetingIDs() = %v", err)
	}
	if !strings.HasPrefix(ids[0], "adhoc:") {
		t.Fatalf("meeting_id = %q, want adhoc: prefix", ids[0])
	}
}

func TestOpenWhisprFieldsOfOneNoteAreOneMeeting(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	var rows []crawler.Row
	for _, id := range []string{"7:transcript", "7:notes", "7:summary", "8:notes"} {
		rows = append(rows, crawler.Row{Source: source.KindOpenWhispr, SourceID: id, WindowStart: start})
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatalf("AssignMeetingIDs() = %v", err)
	}
	if ids[0] != ids[1] || ids[0] != ids[2] {
		t.Errorf("one note got meeting ids %q, %q, %q", ids[0], ids[1], ids[2])
	}
	if ids[3] == ids[0] {
		t.Errorf("another note got the same meeting id %q", ids[3])
	}
}

func TestCalendarHintsKeepRecurringOccurrencesSeparate(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	second := first.AddDate(0, 0, 7)
	rows := []crawler.Row{
		{CalendarICal: "cal-synthetic-series", WindowStart: first, WindowEnd: first.Add(30 * time.Minute)},
		{CalendarICal: "cal-synthetic-series", WindowStart: second, WindowEnd: second.Add(30 * time.Minute)},
		{SourceID: "overlap", WindowStart: second.Add(15 * time.Minute)},
		{SourceID: "between", WindowStart: first.AddDate(0, 0, 4)},
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] == ids[1] {
		t.Errorf("separate occurrences have the same ID %q", ids[0])
	}
	if ids[2] != ids[1] {
		t.Errorf("second occurrence overlap got %q, want %q", ids[2], ids[1])
	}
	if !strings.HasPrefix(ids[3], "adhoc:") {
		t.Errorf("artifact between occurrences got %q, want adhoc", ids[3])
	}
}

func TestGeminiDocumentTabsShareNotesMeetingID(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	var rows []crawler.Row
	for _, id := range []string{"synthetic-doc#notes", "synthetic-doc#transcript", "synthetic-other#notes"} {
		rows = append(rows, crawler.Row{Source: source.KindGMeetGemini, SourceID: id, WindowStart: start})
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatal(err)
	}
	want := "adhoc:" + source.ContentHash("gmeet-geminisynthetic-doc#notes2026-02-01T10:00")
	if ids[0] != want || ids[1] != want {
		t.Errorf("document tab IDs = %q, %q, want both %q", ids[0], ids[1], want)
	}
	if ids[2] == want {
		t.Errorf("another document got the same meeting ID %q", ids[2])
	}
}

func TestMissingCalendarEndUsesStrictTwoHourFallback(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	rows := []crawler.Row{
		{CalendarICal: "cal-synthetic-event", WindowStart: start, WindowEnd: start.Add(3 * time.Hour)},
		{SourceID: "boundary", WindowStart: start.Add(2 * time.Hour)},
		{SourceID: "after-boundary", WindowStart: start.Add(2*time.Hour + time.Second)},
	}
	enrich.ApplyRows(rows, []calendar.Event{{ICalUID: "cal-synthetic-event", Start: start}})
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatal(err)
	}
	if ids[1] != ids[0] {
		t.Errorf("inclusive boundary got meeting ID %q, want %q", ids[1], ids[0])
	}
	if !strings.HasPrefix(ids[2], "adhoc:") {
		t.Errorf("past calendar window got meeting ID %q, want adhoc", ids[2])
	}
}
