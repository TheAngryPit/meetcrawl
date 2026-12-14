package calendar

import "time"

// Event is one Google Calendar event used for optional index-time enrichment.
type Event struct {
	ID                string
	ICalUID           string
	Start             time.Time
	OriginalStart     time.Time
	End               time.Time
	AttendeeCount     int
	AttachmentFileIDs []string
	HangoutLink       string
}

func (e *Event) Contains(point time.Time) bool {
	if e.Start.IsZero() || point.IsZero() || point.Before(e.Start) {
		return false
	}
	end := e.End
	if end.IsZero() {
		end = e.Start.Add(2 * time.Hour)
	}
	return !point.After(end)
}
