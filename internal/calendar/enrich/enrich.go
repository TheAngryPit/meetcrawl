package enrich

import (
	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
)

// ApplyRows refreshes the schedule without changing what the source recorded.
func ApplyRows(rows []crawler.Row, events []calendar.Event) error {
	for i, row := range rows {
		event, err := matchEvent(row, events)
		if err != nil {
			return err
		}
		rows[i].Scheduled = event
	}
	return nil
}
