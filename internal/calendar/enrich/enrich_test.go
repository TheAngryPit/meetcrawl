package enrich_test

import (
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/calendar/enrich"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

var syntheticEvents = []calendar.Event{
	{
		ID:                "cal-event-001",
		ICalUID:           "cal-synthetic-001",
		Start:             time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC),
		End:               time.Date(2026, 1, 15, 14, 30, 0, 0, time.UTC),
		AttendeeCount:     2,
		AttachmentFileIDs: []string{"gdrive-combined-001"},
		HangoutLink:       "https://meet.google.com/krr-xxzz-qqq",
	},
}

func TestMatchByCalendarEventID(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:       source.KindOpenWhispr,
		SourceID:     "1:transcript",
		CalendarICal: "cal-synthetic-001",
		WindowStart:  time.Date(2026, 1, 15, 14, 5, 0, 0, time.UTC),
	}
	ev := enrich.MatchEvent(row, syntheticEvents)
	if ev == nil || ev.ICalUID != "cal-synthetic-001" {
		t.Fatalf("MatchEvent() = %#v, want cal-synthetic-001", ev)
	}
}

func TestMatchByMeetAttachment(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindGMeetGemini,
		SourceID:    "gdrive-combined-001#transcript",
		WindowStart: time.Date(2026, 1, 15, 14, 25, 0, 0, time.UTC),
	}
	ev := enrich.MatchEvent(row, syntheticEvents)
	if ev == nil || ev.ICalUID != "cal-synthetic-001" {
		t.Fatalf("MatchEvent() = %#v, want attachment match", ev)
	}
}

func TestMatchByMeetHangoutLink(t *testing.T) {
	t.Parallel()
	other := calendar.Event{
		ID:          "cal-event-other",
		ICalUID:     "cal-other-series",
		Start:       syntheticEvents[0].Start,
		End:         syntheticEvents[0].End,
		HangoutLink: "https://meet.google.com/other-room",
	}
	row := crawler.Row{
		Source:      source.KindExportFile,
		SourceID:    "sha256:synthetic-txt-id",
		MeetLink:    "https://meet.google.com/krr-xxzz-qqq",
		WindowStart: syntheticEvents[0].Start.Add(5 * time.Minute),
	}
	ev := enrich.MatchEvent(row, append(syntheticEvents, other))
	if ev == nil || ev.ICalUID != "cal-synthetic-001" {
		t.Fatalf("MatchEvent() = %#v, want hangout match", ev)
	}
}

func TestReusableMeetLinkDoesNotMatchOutsideEvent(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindExportFile,
		SourceID:    "sha256:synthetic-txt-id",
		MeetLink:    syntheticEvents[0].HangoutLink,
		WindowStart: syntheticEvents[0].Start.AddDate(0, 0, 7),
	}
	if ev := enrich.MatchEvent(row, syntheticEvents); ev != nil {
		t.Fatalf("MatchEvent() = %#v, want nil for a reusable Meet link without time overlap", ev)
	}
}

func TestDriveAttachmentMatchesOnlyGeminiAndMayArriveLate(t *testing.T) {
	t.Parallel()
	event := syntheticEvents[0]
	event.Start = event.Start.AddDate(0, 1, 0)
	event.End = event.End.AddDate(0, 1, 0)
	grain := crawler.Row{
		Source:      source.KindGrain,
		SourceID:    event.AttachmentFileIDs[0],
		WindowStart: syntheticEvents[0].Start,
	}
	if ev := enrich.MatchEvent(grain, []calendar.Event{event}); ev != nil {
		t.Fatalf("Grain MatchEvent() = %#v, want nil for Drive-only attachment evidence", ev)
	}
	gemini := crawler.Row{
		Source:      source.KindGMeetGemini,
		SourceID:    event.AttachmentFileIDs[0] + "#transcript",
		WindowStart: syntheticEvents[0].Start,
	}
	if ev := enrich.MatchEvent(gemini, []calendar.Event{event}); ev == nil || ev.ID != event.ID {
		t.Fatalf("Gemini MatchEvent() = %#v, want delayed attachment match %q", ev, event.ID)
	}
}

func TestExactEventIDSelectsOccurrenceDespiteTimeMismatch(t *testing.T) {
	t.Parallel()
	first := syntheticEvents[0]
	second := first
	second.ID = "cal-event-002"
	second.ICalUID = "cal-synthetic-002"
	second.Start = first.Start.AddDate(0, 0, 7)
	second.End = first.End.AddDate(0, 0, 7)
	row := crawler.Row{
		Source:       source.KindOpenWhispr,
		CalendarICal: second.ID,
		WindowStart:  first.Start.Add(5 * time.Minute),
	}
	ev := enrich.MatchEvent(row, []calendar.Event{first, second})
	if ev == nil || ev.ID != second.ID {
		t.Fatalf("MatchEvent() = %#v, want exact event %q", ev, second.ID)
	}
}

func TestMatchByTimeOverlap(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindExportFile,
		SourceID:    "sha256:synthetic-vtt-id",
		WindowStart: time.Date(2026, 1, 15, 14, 25, 0, 0, time.UTC),
	}
	ev := enrich.MatchEvent(row, syntheticEvents)
	if ev == nil || ev.ICalUID != "cal-synthetic-001" {
		t.Fatalf("MatchEvent() = %#v, want overlap match", ev)
	}
}

func TestMatchByOverlapBackToBackDeterministic(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindExportFile,
		SourceID:    "sha256:overlap-tie-id",
		WindowStart: time.Date(2026, 1, 15, 14, 30, 0, 0, time.UTC),
	}
	first := calendar.Event{
		ICalUID: "cal-back-to-back-a",
		Start:   time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC),
		End:     time.Date(2026, 1, 15, 14, 30, 0, 0, time.UTC),
	}
	second := calendar.Event{
		ICalUID: "cal-back-to-back-b",
		Start:   time.Date(2026, 1, 15, 14, 30, 0, 0, time.UTC),
		End:     time.Date(2026, 1, 15, 15, 0, 0, 0, time.UTC),
	}
	orders := [][]calendar.Event{
		{first, second},
		{second, first},
	}
	var want string
	for i, events := range orders {
		ev := enrich.MatchEvent(row, events)
		if ev == nil {
			t.Fatal("MatchEvent() = nil, want overlap match")
		}
		if i == 0 {
			want = ev.ICalUID
		} else if ev.ICalUID != want {
			t.Fatalf("order %d ICalUID = %q, want %q", i, ev.ICalUID, want)
		}
	}
	if want != "cal-back-to-back-b" {
		t.Fatalf("picked %q, want cal-back-to-back-b (closest event start to 14:30 boundary)", want)
	}
}

func TestMatchByOverlapStrictNoLeadPadding(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindExportFile,
		SourceID:    "sha256:before-event-id",
		WindowStart: time.Date(2026, 1, 15, 13, 55, 0, 0, time.UTC),
	}
	ev := enrich.MatchEvent(row, syntheticEvents)
	if ev != nil {
		t.Fatalf("MatchEvent() = %#v, want nil (5 min before event start)", ev)
	}
}

func TestNoEnrichmentWithoutEvents(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindGMeetGemini,
		SourceID:    "gdrive-combined-001#notes",
		WindowStart: time.Date(2026, 1, 15, 14, 25, 0, 0, time.UTC),
	}
	rows := []crawler.Row{row}
	enrich.ApplyRows(rows, nil)
	if rows[0].CalendarICal != "" {
		t.Fatalf("CalendarICal = %q, want empty without events", rows[0].CalendarICal)
	}
	ev := enrich.MatchEvent(row, nil)
	if ev != nil {
		t.Fatal("expected no match without calendar events")
	}
}

func TestRecurringEventSignalsSelectOccurrence(t *testing.T) {
	t.Parallel()
	first := syntheticEvents[0]
	second := first
	second.ID = "cal-event-002"
	second.Start = first.Start.AddDate(0, 0, 7)
	second.End = first.End.AddDate(0, 0, 7)

	cases := []struct {
		name string
		row  crawler.Row
	}{
		{
			name: "shared UID",
			row: crawler.Row{
				CalendarICal: first.ICalUID,
				WindowStart:  second.Start.Add(5 * time.Minute),
			},
		},
		{
			name: "shared attachment",
			row: crawler.Row{
				Source:      source.KindGMeetGemini,
				SourceID:    first.AttachmentFileIDs[0] + "#notes",
				WindowStart: second.End.Add(5 * time.Minute),
			},
		},
		{
			name: "shared Meet link",
			row: crawler.Row{
				MeetLink:    first.HangoutLink,
				WindowStart: second.Start.Add(5 * time.Minute),
			},
		},
		{
			name: "exact instance ID",
			row: crawler.Row{
				CalendarICal: second.ID,
				WindowStart:  first.Start.Add(5 * time.Minute),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, events := range [][]calendar.Event{{first, second}, {second, first}} {
				ev := enrich.MatchEvent(tc.row, events)
				if ev == nil || ev.ID != second.ID {
					t.Errorf("MatchEvent(order %q, %q) = %#v, want instance %q", events[0].ID, events[1].ID, ev, second.ID)
				}
			}
		})
	}
}

func TestPartialCalendarKeepsRecordingFacts(t *testing.T) {
	t.Parallel()
	ev := syntheticEvents[0]
	next := ev.Start.AddDate(0, 0, 7)
	other := calendar.Event{ICalUID: "unrelated", Start: next, End: next.Add(time.Hour)}
	rows := []crawler.Row{
		{CalendarICal: ev.ICalUID, WindowStart: ev.Start.Add(time.Minute)},
		{CalendarICal: ev.ICalUID, WindowStart: next},
	}
	enrich.ApplyRows(rows, []calendar.Event{ev, other})
	if rows[0].Scheduled == nil || !rows[0].WindowStart.Equal(ev.Start.Add(time.Minute)) || rows[0].Participants != "" {
		t.Errorf("calendar replaced recorder facts: %+v", rows[0])
	}
	if rows[1].Scheduled != nil || !rows[1].WindowStart.Equal(next) || rows[1].CalendarICal != ev.ICalUID {
		t.Errorf("missing occurrence reassigned: %+v", rows[1])
	}
}
