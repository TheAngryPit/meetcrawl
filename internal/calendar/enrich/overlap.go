package enrich

import (
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
)

func preferredOccurrence(a, b *calendar.Event, point time.Time) bool {
	if !point.IsZero() {
		aOverlaps := windowOverlaps(a.Start, a.End, point)
		bOverlaps := windowOverlaps(b.Start, b.End, point)
		if aOverlaps != bOverlaps {
			return aOverlaps
		}
		aDist := absDuration(a.Start.Sub(point))
		bDist := absDuration(b.Start.Sub(point))
		if aDist != bDist {
			return aDist < bDist
		}
	}
	if !a.Start.Equal(b.Start) {
		return a.Start.Before(b.Start)
	}
	if a.ICalUID != b.ICalUID {
		return a.ICalUID < b.ICalUID
	}
	if a.ID != b.ID {
		return a.ID < b.ID
	}
	if !a.End.Equal(b.End) {
		return a.End.After(b.End)
	}
	return a.AttendeeCount > b.AttendeeCount
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
