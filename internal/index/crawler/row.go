package crawler

import (
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"

	"github.com/TheAngryPit/meetcrawl/internal/source"
)

// Row is one artifact row read from a crawler archive (read-only).
type Row struct {
	Source         source.Kind
	SourceID       string
	SourceRevision string
	Fidelity       source.Fidelity
	Privacy        source.PrivacyClass
	NormalizedText string
	ContentHash    string
	ProvenanceHash string
	WindowStart    time.Time
	WindowEnd      time.Time
	Language       string
	CalendarICal   string
	Scheduled      *calendar.Event
	MeetLink       string
	Participants   string
}

// Occurrence keeps the scheduled window separate from the source recording.
func (r Row) Occurrence() calendar.Event {
	if r.Scheduled != nil {
		return *r.Scheduled
	}
	return calendar.Event{ICalUID: r.CalendarICal, Start: r.WindowStart, End: r.WindowEnd}
}
