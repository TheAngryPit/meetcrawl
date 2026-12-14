package enrich

import (
	"errors"
	"slices"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

// MatchEvent picks the strongest match, then resolves repeated cues by time.
func MatchEvent(row crawler.Row, events []calendar.Event) *calendar.Event {
	event, _ := matchEvent(row, events)
	return event
}

func matchEvent(row crawler.Row, events []calendar.Event) (*calendar.Event, error) {
	hint := strings.TrimSpace(row.CalendarICal)
	fileID, _, _ := strings.Cut(strings.TrimSpace(row.SourceID), "#")
	link := strings.TrimSpace(row.MeetLink)

	var best *calendar.Event
	var bestPriority int
	var ambiguous bool
	for i := range events {
		ev := &events[i]
		if ev.Start.IsZero() || strings.TrimSpace(ev.ICalUID) == "" {
			continue
		}
		// A series UID recurs. Only an instance ID identifies a particular date.
		var priority int
		switch {
		case hint != "" && ev.ID == hint:
			priority = 5
		case hint != "" && ev.ICalUID == hint:
			priority = 4
		case row.Source == source.KindGMeetGemini && fileID != "" && slices.Contains(ev.AttachmentFileIDs, fileID):
			priority = 3
		case link != "" && ev.HangoutLink == link && ev.Contains(row.WindowStart):
			priority = 2
		case ev.Contains(row.WindowStart):
			priority = 1
		default:
			continue
		}
		// Event ID ordering cannot distinguish two moves into the same slot.
		if best != nil && priority == bestPriority && ev.ICalUID == best.ICalUID &&
			ev.Start.Equal(best.Start) && ev.Contains(row.WindowStart) == best.Contains(row.WindowStart) &&
			(ambiguous || !ev.OriginalStart.Equal(best.OriginalStart)) {
			ambiguous = true
			continue
		}
		if best == nil || priority > bestPriority ||
			(priority == bestPriority && preferredOccurrence(ev, best, row.WindowStart)) {
			ambiguous = false
			best = ev
			bestPriority = priority
		}
	}
	// A known series with a missing date must not fall through to an
	// unrelated meeting at the same time. Unknown hints can still use time.
	if best != nil && hint == best.ICalUID && hint != best.ID && !best.Contains(row.WindowStart) {
		return nil, nil
	}
	if ambiguous {
		return nil, errors.New("ambiguous recurring calendar events share a scheduled start; resolve the overlapping occurrences before rebuilding")
	}
	return best, nil
}
