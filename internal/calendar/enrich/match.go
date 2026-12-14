package enrich

import (
	"slices"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
)

// MatchEvent picks the strongest match, then resolves repeated cues by time.
func MatchEvent(row crawler.Row, events []calendar.Event) *calendar.Event {
	hint := strings.TrimSpace(row.CalendarICal)
	fileID, _, _ := strings.Cut(strings.TrimSpace(row.SourceID), "#")
	link := strings.TrimSpace(row.MeetLink)

	var best *calendar.Event
	var bestPriority int
	for i := range events {
		ev := &events[i]
		if ev.Start.IsZero() || strings.TrimSpace(ev.ICalUID) == "" {
			continue
		}
		// A series UID recurs. Only an instance ID identifies a particular date.
		var priority int
		switch {
		case hint != "" && ev.ID == hint:
			priority = 4
		case hint != "" && (ev.ICalUID != hint || !ev.Contains(row.WindowStart)):
			continue
		case fileID != "" && slices.Contains(ev.AttachmentFileIDs, fileID):
			priority = 3
		case link != "" && ev.HangoutLink == link:
			priority = 2
		case ev.Contains(row.WindowStart):
			priority = 1
		default:
			continue
		}
		if best == nil || priority > bestPriority ||
			(priority == bestPriority && preferredOccurrence(ev, best, row.WindowStart)) {
			best = ev
			bestPriority = priority
		}
	}
	return best
}
