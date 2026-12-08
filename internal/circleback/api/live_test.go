package api

import "testing"

func TestParseNextCursor(t *testing.T) {
	t.Parallel()
	link := `</api/meetings?cursor=eyJwYWdlIjoxfQ>; rel="next"`
	got := parseNextCursor(link)
	if got != "eyJwYWdlIjoxfQ" {
		t.Fatalf("cursor = %q", got)
	}
}
