package build

import (
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/index"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func TestRestrictedAnchoredMeetingIDTracksSourceFingerprintNotSchedule(t *testing.T) {
	t.Parallel()
	original := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	firstSchedule := original
	rescheduled := original.Add(24 * time.Hour)
	row := crawler.Row{
		Source:         source.KindGMeetGemini,
		SourceID:       "doc-synthetic#notes",
		SourceRevision: "rev-1",
		Fidelity:       source.FidelityNotes,
		Privacy:        source.PrivacyRestricted,
		ContentHash:    "content-v1",
		Language:       "en",
		WindowStart:    original.Add(5 * time.Minute),
		WindowEnd:      original.Add(35 * time.Minute),
		Participants:   `["person-a"]`,
		Scheduled:      &calendar.Event{ICalUID: "cal-synthetic-anchor", Start: firstSchedule, End: firstSchedule.Add(time.Hour), OriginalStart: original},
	}
	firstID, firstStart, firstOriginal := indexRestrictedMeeting(t, []crawler.Row{row})
	row.Scheduled = &calendar.Event{ICalUID: "cal-synthetic-anchor", Start: rescheduled, End: rescheduled.Add(time.Hour), OriginalStart: original}
	rescheduledID, newStart, newOriginal := indexRestrictedMeeting(t, []crawler.Row{row})
	if firstID != rescheduledID {
		t.Fatalf("unchanged recording lost its allowlist ID on reschedule: %q != %q", firstID, rescheduledID)
	}
	if firstStart == newStart || newStart != rescheduled.Format(time.RFC3339) {
		t.Fatalf("event_start_utc did not track current schedule: first=%q new=%q", firstStart, newStart)
	}
	if firstOriginal != original.Format(time.RFC3339) || newOriginal != firstOriginal {
		t.Fatalf("original_start_utc = %q then %q, want stable anchor %q", firstOriginal, newOriginal, original.Format(time.RFC3339))
	}

	for name, mutate := range map[string]func(*crawler.Row){
		"content":      func(r *crawler.Row) { r.ContentHash = "content-v2" },
		"participants": func(r *crawler.Row) { r.Participants = `["person-b"]` },
		"revision":     func(r *crawler.Row) { r.SourceRevision = "rev-2" },
		"window":       func(r *crawler.Row) { r.WindowEnd = r.WindowEnd.Add(time.Minute) },
		"source id":    func(r *crawler.Row) { r.SourceID = "other-doc#notes" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := row
			changed.Scheduled = &calendar.Event{ICalUID: "cal-synthetic-anchor", Start: rescheduled, End: rescheduled.Add(time.Hour), OriginalStart: original}
			mutate(&changed)
			changedID, _, _ := indexRestrictedMeeting(t, []crawler.Row{changed})
			if changedID == firstID {
				t.Errorf("edited %s reused restricted meeting ID %q", name, firstID)
			}
		})
	}

	added := row
	added.Scheduled = &calendar.Event{ICalUID: "cal-synthetic-anchor", Start: rescheduled, End: rescheduled.Add(time.Hour), OriginalStart: original}
	added.SourceID = "second-recording#notes"
	added.ContentHash = "second-content"
	addedID, _, _ := indexRestrictedMeeting(t, []crawler.Row{row, added})
	if addedID == firstID {
		t.Errorf("added source reused restricted meeting ID %q", firstID)
	}
}

func indexRestrictedMeeting(t *testing.T, rows []crawler.Row) (meetingID, eventStart, originalStart string) {
	t.Helper()
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatalf("AssignMeetingIDs() = %v", err)
	}
	meetings, _, err := assemble(rows, ids)
	if err != nil {
		t.Fatalf("assemble() = %v", err)
	}
	if len(meetings) != 1 {
		t.Fatalf("assembled %d meetings, want 1", len(meetings))
	}
	return meetings[0].MeetingID, meetings[0].EventStartUTC, meetings[0].OriginalStartUTC
}
