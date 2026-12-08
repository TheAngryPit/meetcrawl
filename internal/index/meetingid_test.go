package index_test

import (
	"strings"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/index"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func TestAdhocMeetingIDPrefix(t *testing.T) {
	t.Parallel()
	row := crawler.Row{
		Source:      source.KindGMeetGemini,
		SourceID:    "gdrive-adhoc-001",
		WindowStart: time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC),
	}
	ids, err := index.AssignMeetingIDs([]crawler.Row{row})
	if err != nil {
		t.Fatalf("AssignMeetingIDs() = %v", err)
	}
	if !strings.HasPrefix(ids[0], "adhoc:") {
		t.Fatalf("meeting_id = %q, want adhoc: prefix", ids[0])
	}
}

func TestOpenWhisprFieldsOfOneNoteAreOneMeeting(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	var rows []crawler.Row
	for _, id := range []string{"7:transcript", "7:notes", "7:summary", "8:notes"} {
		rows = append(rows, crawler.Row{Source: source.KindOpenWhispr, SourceID: id, WindowStart: start})
	}
	ids, err := index.AssignMeetingIDs(rows)
	if err != nil {
		t.Fatalf("AssignMeetingIDs() = %v", err)
	}
	if ids[0] != ids[1] || ids[0] != ids[2] {
		t.Errorf("one note got meeting ids %q, %q, %q", ids[0], ids[1], ids[2])
	}
	if ids[3] == ids[0] {
		t.Errorf("another note got the same meeting id %q", ids[3])
	}
}
