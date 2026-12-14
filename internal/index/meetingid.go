package index

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/calendar/enrich"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

// AssignMeetingIDs maps each crawler row to a meeting_id (docs/SPEC.md section 6).
func AssignMeetingIDs(rows []crawler.Row) (map[int]string, error) {
	events, starts := collectCalendarEvents(rows)
	ids := make(map[int]string, len(rows))
	// Resolve hints and time-only matches exactly as before. Promote the group
	// only when all known original starts agree on a single occurrence.
	anchors := make(map[string]string)
	for i, row := range rows {
		slot, err := meetingIDForRow(row, starts[i], events)
		if err != nil {
			return nil, err
		}
		ids[i] = slot
		ev := row.Occurrence()
		if ev.OriginalStart.IsZero() {
			continue
		}
		uid := strings.TrimSpace(ev.ICalUID)
		if uid == "" || ev.Start.IsZero() {
			return nil, fmt.Errorf("index: original start requires iCalUID and scheduled start")
		}
		payload := "calendar-occurrence-original-v1|" + uid + "|" + ev.OriginalStart.UTC().Format(time.RFC3339)
		sum := sha256.Sum256([]byte(payload))
		id := hex.EncodeToString(sum[:])
		ids[i] = id
		if prior, ok := anchors[slot]; ok && prior != id {
			anchors[slot] = "" // Multiple occurrences moved to this slot.
		} else {
			anchors[slot] = id
		}
	}
	for i, slot := range ids {
		if id := anchors[slot]; id != "" && rows[i].Occurrence().OriginalStart.IsZero() {
			ids[i] = id
		}
	}
	return ids, nil
}

func collectCalendarEvents(rows []crawler.Row) ([]calendar.Event, []time.Time) {
	byUID := make(map[string][]int)
	for i, row := range rows {
		uid := strings.TrimSpace(row.Occurrence().ICalUID)
		if uid != "" && !row.Occurrence().Start.IsZero() {
			byUID[uid] = append(byUID[uid], i)
		}
	}
	starts := make([]time.Time, len(rows))
	var events []calendar.Event
	for uid, indices := range byUID {
		slices.SortFunc(indices, func(i, j int) int {
			return rows[i].Occurrence().Start.Compare(rows[j].Occurrence().Start)
		})
		var current *calendar.Event
		for _, i := range indices {
			row := rows[i]
			window := row.Occurrence()
			start := window.Start.UTC()
			if current == nil || !current.Contains(start) || (row.Scheduled != nil && !current.Start.Equal(start)) {
				events = append(events, calendar.Event{ICalUID: uid, Start: start, End: window.End, OriginalStart: window.OriginalStart})
				current = &events[len(events)-1]
			}
			if window.End.After(current.End) {
				current.End = window.End
			}
			starts[i] = current.Start
		}
	}
	return events, starts
}

func meetingIDForRow(row crawler.Row, start time.Time, events []calendar.Event) (string, error) {
	if !start.IsZero() {
		return calendarMeetingID(strings.TrimSpace(row.Occurrence().ICalUID), start)
	}
	if ev := enrich.MatchEvent(crawler.Row{WindowStart: row.WindowStart}, events); ev != nil {
		if !ev.OriginalStart.IsZero() {
			payload := "calendar-occurrence-original-v1|" + strings.TrimSpace(ev.ICalUID) + "|" + ev.OriginalStart.UTC().Format(time.RFC3339)
			sum := sha256.Sum256([]byte(payload))
			return hex.EncodeToString(sum[:]), nil
		}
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
