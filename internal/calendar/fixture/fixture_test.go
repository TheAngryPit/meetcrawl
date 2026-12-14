package fixture

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
)

func TestLoadDirParsesOriginalStartTime(t *testing.T) {
	const data = `{"version":1,"events":[
		{"id":"moved-datetime","iCalUID":"series-1","start":"2026-02-08T11:00:00Z","originalStartTime":{"dateTime":"2026-02-01T10:00:00Z"}},
		{"id":"moved-date","iCalUID":"series-2","start":"2026-02-09T00:00:00Z","originalStartTime":{"date":"2026-02-02"}},
		{"id":"single","iCalUID":"series-3","start":"2026-02-10T12:00:00Z"}
	]}`
	events := loadFixtureJSON(t, data)
	if len(events) != 3 {
		t.Fatalf("LoadDir() events = %d, want 3", len(events))
	}
	if got, want := events[0].Start, time.Date(2026, 2, 8, 11, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("moved scheduled start = %s, want %s", got, want)
	}
	if got, want := events[0].OriginalStart, time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("moved original start = %s, want %s", got, want)
	}
	if got, want := events[1].OriginalStart, time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("all-day original start = %s, want %s", got, want)
	}
	if !events[2].OriginalStart.IsZero() {
		t.Fatalf("missing original start = %s, want zero", events[2].OriginalStart)
	}
}

func TestLoadDirRejectsMalformedOriginalStartTime(t *testing.T) {
	for name, original := range map[string]string{
		"invalid date": `"date":"not-a-date"`,
		"empty object": "",
	} {
		t.Run(name, func(t *testing.T) {
			data := `{"version":1,"events":[{"id":"bad","iCalUID":"series","start":"2026-02-08T11:00:00Z","originalStartTime":{` + original + `}}]}`
			if _, err := loadFixtureJSONResult(t, data); err == nil {
				t.Fatal("LoadDir() error = nil, want malformed originalStartTime error")
			}
		})
	}
}

func loadFixtureJSON(t *testing.T, data string) []calendar.Event {
	t.Helper()
	events, err := loadFixtureJSONResult(t, data)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func loadFixtureJSONResult(t *testing.T, data string) ([]calendar.Event, error) {
	t.Helper()
	return LoadDir(writeFixture(t, data))
}

func writeFixture(t *testing.T, data string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "events.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
