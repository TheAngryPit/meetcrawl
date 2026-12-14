package enrich

import (
	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
)

// ApplyRows refreshes the schedule without changing what the source recorded.
func ApplyRows(rows []crawler.Row, events []calendar.Event) {
	for i, row := range rows {
		rows[i].Scheduled = MatchEvent(row, events)
	}
}
