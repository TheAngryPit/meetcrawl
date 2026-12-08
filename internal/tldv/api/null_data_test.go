package api

import "testing"

func TestNullOrAbsentDataIsAnEmptyTranscript(t *testing.T) {
	for _, body := range []string{`{"id":"a","meetingId":"m","data":null}`, `{"id":"a","meetingId":"m"}`} {
		items, err := ParseTranscriptItems([]byte(body))
		if err != nil || len(items) != 0 {
			t.Fatalf("ParseTranscriptItems(%s) = %d items, %v", body, len(items), err)
		}
	}
	if _, err := ParseTranscriptItems([]byte(`{"error":"synthetic"}`)); err == nil {
		t.Fatal("an unrelated object parsed as an empty transcript")
	}
}
