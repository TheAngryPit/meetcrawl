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

func TestOverlappingSourceCalendarHintsShareOccurrenceIndependentOfOrder(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	rows := []crawler.Row{
		{SourceID: "recording-later", CalendarICal: "cal-synthetic-source-only", WindowStart: first.Add(time.Minute), WindowEnd: first.Add(35 * time.Minute)},
		{SourceID: "recording-first", CalendarICal: "cal-synthetic-source-only", WindowStart: first, WindowEnd: first.Add(30 * time.Minute)},
	}
	assertOneSourceOccurrence := func(rows []crawler.Row) string {
		t.Helper()
		ids, err := index.AssignMeetingIDs(rows)
		if err != nil {
			t.Fatalf("AssignMeetingIDs() = %v", err)
		}
		if ids[0] != ids[1] {
			t.Fatalf("overlapping recordings split into %q and %q", ids[0], ids[1])
		}
		return ids[0]
	}
	firstOrder := assertOneSourceOccurrence(rows)
	reversed := []crawler.Row{rows[1], rows[0]}
	if got := assertOneSourceOccurrence(reversed); got != firstOrder {
		t.Errorf("source row order changed meeting ID from %q to %q", firstOrder, got)
	}
}

func TestSourceCalendarHintsKeepNonoverlappingOccurrencesSeparate(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	rows := []crawler.Row{
		{SourceID: "first", CalendarICal: "cal-synthetic-source-only", WindowStart: first, WindowEnd: first.Add(30 * time.Minute)},
		{SourceID: "second", CalendarICal: "cal-synthetic-source-only", WindowStart: first.Add(time.Hour), WindowEnd: first.Add(90 * time.Minute)},
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] == ids[1] {
		t.Errorf("nonoverlapping occurrences share meeting ID %q", ids[0])
	}
}

func TestSourceCalendarHintsUseFirstStartForTwoHourFallback(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	rows := []crawler.Row{
		{SourceID: "first", CalendarICal: "cal-synthetic-source-only", WindowStart: first},
		{SourceID: "boundary", CalendarICal: "cal-synthetic-source-only", WindowStart: first.Add(2 * time.Hour)},
		{SourceID: "after", CalendarICal: "cal-synthetic-source-only", WindowStart: first.Add(2*time.Hour + time.Second)},
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] != ids[1] {
		t.Errorf("recording at the two-hour boundary got %q, want %q", ids[1], ids[0])
	}
	if ids[2] == ids[0] {
		t.Errorf("recording after the two-hour boundary got shared ID %q", ids[2])
	}
}

func TestMatchedOverlappingScheduledOccurrencesRemainSeparate(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	second := first.Add(time.Minute)
	events := []calendar.Event{
		{ID: "cal-event-first", ICalUID: "cal-synthetic-overlap", Start: first, End: first.Add(time.Hour)},
		{ID: "cal-event-second", ICalUID: "cal-synthetic-overlap", Start: second, End: second.Add(time.Hour)},
	}
	rows := []crawler.Row{
		{SourceID: "first", CalendarICal: "cal-synthetic-overlap", WindowStart: first},
		{SourceID: "second", CalendarICal: "cal-synthetic-overlap", WindowStart: second},
	}
	enrich.ApplyRows(rows, events)
	if !rows[0].WindowStart.Equal(first) || !rows[1].WindowStart.Equal(second) {
		t.Fatalf("matched window starts = %s, %s; want scheduled starts %s, %s", rows[0].WindowStart, rows[1].WindowStart, first, second)
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] == ids[1] {
		t.Errorf("overlapping scheduled occurrences share meeting ID %q", ids[0])
	}
}

func TestOriginalStartKeepsRecurringOccurrenceIdentityAcrossReschedule(t *testing.T) {
	t.Parallel()
	uid := "cal-synthetic-recurring"
	original := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	oldSlot := original
	newSlot := time.Date(2026, 1, 16, 16, 30, 0, 0, time.UTC)
	otherOriginal := original.AddDate(0, 0, 7)
	rows := []crawler.Row{
		{SourceID: "recording-rescheduled", Scheduled: &calendar.Event{ICalUID: uid, Start: oldSlot, OriginalStart: original}},
		{SourceID: "recording-rescheduled", Scheduled: &calendar.Event{ICalUID: uid, Start: newSlot, OriginalStart: original}},
		{SourceID: "next-week", Scheduled: &calendar.Event{ICalUID: uid, Start: newSlot, OriginalStart: otherOriginal}},
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatalf("AssignMeetingIDs() = %v", err)
	}
	if ids[0] != ids[1] {
		t.Errorf("rescheduling changed anchored meeting ID: old=%q new=%q", ids[0], ids[1])
	}
	if ids[1] == ids[2] {
		t.Errorf("distinct recurrences moved onto one slot share meeting ID %q", ids[1])
	}
	legacy, err := index.AssignMeetingIDs([]crawler.Row{{SourceID: "legacy", Scheduled: &calendar.Event{ICalUID: uid, Start: original}}})
	if err != nil {
		t.Fatalf("legacy AssignMeetingIDs() = %v", err)
	}
	if ids[0] == legacy[0] {
		t.Errorf("anchored occurrence reused legacy permission ID %q", ids[0])
	}
}

func TestUnanchoredRowJoinsUniqueOriginalAnchorButNotAmbiguousAnchors(t *testing.T) {
	t.Parallel()
	uid := "cal-synthetic-anchor-mix"
	slot := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	firstOriginal := slot.AddDate(0, 0, -7)
	secondOriginal := slot.AddDate(0, 0, -14)
	anchored := crawler.Row{CalendarICal: uid, WindowStart: slot, WindowEnd: slot.Add(time.Hour), Scheduled: &calendar.Event{ICalUID: uid, Start: slot, End: slot.Add(time.Hour), OriginalStart: firstOriginal}}
	unanchored := crawler.Row{CalendarICal: uid, WindowStart: slot.Add(30 * time.Minute), WindowEnd: slot.Add(50 * time.Minute)}
	ids, err := index.AssignMeetingIDs([]crawler.Row{anchored, unanchored})
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] != ids[1] {
		t.Fatalf("unanchored row did not join the unique matching anchor: %q != %q", ids[0], ids[1])
	}
	explicitlyScheduledElsewhere := crawler.Row{CalendarICal: uid, Scheduled: &calendar.Event{ICalUID: uid, Start: slot.Add(30 * time.Minute), End: slot.Add(90 * time.Minute)}}
	ids, err = index.AssignMeetingIDs([]crawler.Row{anchored, explicitlyScheduledElsewhere})
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] == ids[1] {
		t.Fatalf("explicitly scheduled different slot was folded into anchor %q", ids[0])
	}

	other := anchored
	other.Scheduled = &calendar.Event{ICalUID: uid, Start: slot, End: slot.Add(time.Hour), OriginalStart: secondOriginal}
	ids, err = index.AssignMeetingIDs([]crawler.Row{anchored, other, unanchored})
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] == ids[1] {
		t.Fatalf("distinct anchors at the same schedule slot collapsed into %q", ids[0])
	}
	if ids[2] == ids[0] || ids[2] == ids[1] {
		t.Errorf("ambiguous unanchored row was assigned to an anchor: %q, %q, %q", ids[0], ids[1], ids[2])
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

func TestTimeOnlyHintDoesNotPickAnArbitraryMovedOccurrence(t *testing.T) {
	slot := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	first := crawler.Row{Scheduled: &calendar.Event{ICalUID: "synthetic-series", Start: slot, OriginalStart: slot.AddDate(0, 0, -7)}}
	second := crawler.Row{Scheduled: &calendar.Event{ICalUID: "synthetic-series", Start: slot, OriginalStart: slot.AddDate(0, 0, -14)}}
	hint := crawler.Row{WindowStart: slot.Add(time.Minute)}
	for _, rows := range [][]crawler.Row{{first, second, hint}, {second, first, hint}} {
		ids, err := index.AssignMeetingIDs(rows)
		if err != nil {
			t.Fatal(err)
		}
		if ids[2] == ids[0] || ids[2] == ids[1] {
			t.Fatal("time alone selected an ambiguous occurrence")
		}
	}
}
