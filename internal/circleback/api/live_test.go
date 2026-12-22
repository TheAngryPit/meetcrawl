package api

import "testing"

func TestParseNextCursor(t *testing.T) {
	t.Parallel()
	link := `</api/meetings?cursor=eyJwYWdlIjoxfQ>; rel="next"`
	got, err := mediaCursor([]string{`</api/meetings?cursor=p>; rel="prev"`, link})
	if err != nil {
		t.Fatal(err)
	}
	if got != "eyJwYWdlIjoxfQ" {
		t.Fatalf("cursor = %q", got)
	}
}
