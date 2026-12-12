package enrich

import (
	"slices"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
)

const (
	hangoutMatch = 1 << iota
	attachmentMatch
	uidMatch
	instanceMatch
)

// MatchEvent picks the strongest match, then resolves repeated cues by time.
func MatchEvent(row crawler.Row, events []calendar.Event) *calendar.Event {
	hint := strings.TrimSpace(row.CalendarICal)
	fileID := attachmentDriveFileID(row)
	link := strings.TrimSpace(row.MeetLink)

	var best *calendar.Event
	var bestPriority int
	for i := range events {
		ev := &events[i]
		if ev.Start.IsZero() || strings.TrimSpace(ev.ICalUID) == "" {
			continue
		}
		priority := matchPriority(ev, hint, fileID, link)
		if priority == 0 && !windowOverlaps(ev.Start, ev.End, row.WindowStart) {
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

func matchPriority(ev *calendar.Event, hint, fileID, link string) int {
	var priority int
	if hint != "" && ev.ID == hint {
		priority |= instanceMatch
	}
	if hint != "" && ev.ICalUID == hint {
		priority |= uidMatch
	}
	if fileID != "" && slices.Contains(ev.AttachmentFileIDs, fileID) {
		priority |= attachmentMatch
	}
	if link != "" && ev.HangoutLink == link {
		priority |= hangoutMatch
	}
	return priority
}

// attachmentDriveFileID returns a Drive file id when the adapter encoded one in source_id (prefix before "#").
func attachmentDriveFileID(row crawler.Row) string {
	fileID, _, _ := strings.Cut(strings.TrimSpace(row.SourceID), "#")
	return fileID
}

func windowOverlaps(start, end, point time.Time) bool {
	if start.IsZero() || point.IsZero() {
		return false
	}
	if end.IsZero() {
		end = start.Add(2 * time.Hour)
	}
	return !point.Before(start) && !point.After(end)
}
