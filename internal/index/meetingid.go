package index

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/calendar/enrich"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type occurrenceKey struct {
	uid   string
	start time.Time
}

// AssignMeetingIDs maps each crawler row to a meeting_id (docs/SPEC.md section 6).
func AssignMeetingIDs(rows []crawler.Row) (map[int]string, error) {
	events := collectCalendarEvents(rows)
	ids := make(map[int]string, len(rows))
	for i, row := range rows {
		id, err := meetingIDForRow(row, events)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

func collectCalendarEvents(rows []crawler.Row) []calendar.Event {
	byOccurrence := map[occurrenceKey]calendar.Event{}
	for _, row := range rows {
		ical := strings.TrimSpace(row.CalendarICal)
		if ical == "" || row.WindowStart.IsZero() {
			continue
		}
		start := row.WindowStart.UTC()
		key := occurrenceKey{uid: ical, start: start.Truncate(time.Second)}
		ev, ok := byOccurrence[key]
		if !ok {
			ev = calendar.Event{ICalUID: ical, Start: start, End: row.WindowEnd}
		}
		if start.Before(ev.Start) {
			ev.Start = start
		}
		if row.WindowEnd.After(ev.End) {
			ev.End = row.WindowEnd
		}
		byOccurrence[key] = ev
	}
	out := make([]calendar.Event, 0, len(byOccurrence))
	for _, ev := range byOccurrence {
		out = append(out, ev)
	}
	return out
}

func meetingIDForRow(row crawler.Row, events []calendar.Event) (string, error) {
	ical := strings.TrimSpace(row.CalendarICal)
	if ical != "" && !row.WindowStart.IsZero() {
		return calendarMeetingID(ical, row.WindowStart)
	}
	if ev := enrich.MatchEvent(crawler.Row{WindowStart: row.WindowStart}, events); ev != nil {
		return calendarMeetingID(ev.ICalUID, ev.Start)
	}
	return adhocMeetingID(row)
}

func calendarMeetingID(ical string, start time.Time) (string, error) {
	if ical == "" || start.IsZero() {
		return "", fmt.Errorf("index: calendar event missing iCalUID or start")
	}
	payload := ical + "|" + start.UTC().Format(time.RFC3339)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:]), nil
}

func adhocMeetingID(row crawler.Row) (string, error) {
	start := row.WindowStart
	if start.IsZero() {
		start = time.Unix(0, 0).UTC()
	}
	minute := start.UTC().Truncate(time.Minute).Format("2006-01-02T15:04")
	payload := row.Source.String() + recordingID(row) + minute
	sum := sha256.Sum256([]byte(payload))
	return "adhoc:" + hex.EncodeToString(sum[:]), nil
}

func recordingID(row crawler.Row) string {
	switch row.Source {
	case source.KindOpenWhispr:
		id, _, _ := strings.Cut(row.SourceID, ":")
		return id
	case source.KindGMeetGemini:
		if id, ok := strings.CutSuffix(row.SourceID, "#transcript"); ok {
			return id + "#notes"
		}
	}
	return row.SourceID
}

// BestMeetingFidelity returns the highest fidelity among rows in one meeting.
func BestMeetingFidelity(rows []crawler.Row) source.Fidelity {
	var best source.Fidelity
	for _, row := range rows {
		best = source.BestFidelity(best, row.Fidelity)
	}
	return best
}

// StrictestPrivacy picks the most restrictive class among artifacts, or private when there are none.
func StrictestPrivacy(classes []source.PrivacyClass) source.PrivacyClass {
	var best source.PrivacyClass
	for _, class := range classes {
		if privacyRank(class) > privacyRank(best) {
			best = class
		}
	}
	if best == "" {
		return source.PrivacyPrivate
	}
	return best
}

func privacyRank(p source.PrivacyClass) int {
	switch p {
	case source.PrivacyShareable:
		return 1
	case source.PrivacyPrivate:
		return 2
	case source.PrivacyRestricted:
		return 3
	default:
		return 0
	}
}
