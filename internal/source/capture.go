package source

import "encoding/json"

// CaptureCounts counts records returned within the configured scope of a
// successful listing. A document or note may produce several artifacts.
type CaptureCounts struct {
	Listed       int `json:"listed"`
	Captured     int `json:"captured"`
	NoTranscript int `json:"no_transcript"`
	Empty        int `json:"empty"`
	Unsupported  int `json:"unsupported"`
}

func (c CaptureCounts) Valid() bool {
	return c.Captured > 0 && c.NoTranscript >= 0 && c.Empty >= 0 && c.Unsupported >= 0 &&
		c.Listed == c.Captured+c.NoTranscript+c.Empty+c.Unsupported
}

// ParseCaptureCounts keeps legacy free-form sync details out of reports.
func ParseCaptureCounts(detail string) *CaptureCounts {
	var counts CaptureCounts
	if json.Unmarshal([]byte(detail), &counts) != nil || !counts.Valid() {
		return nil
	}
	return &counts
}
