package imports

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatGPTExport(t *testing.T) {
	valid := `{"format":"meetcrawl.chatgpt-meetings.v1","complete":true,"notes":[{"id":"synthetic-1","title":"Synthetic","summary":"Synthetic notes","summary_status":"ready","transcript":"Synthetic transcript","transcript_status":"ready","source":{"id":"synthetic-1","extra":"retained","response":{"test":true}}},{"id":"synthetic-2","title":"Unavailable","summary":null,"summary_status":"unavailable","transcript":null,"transcript_status":"unavailable","source":{"id":"synthetic-2","response":{"test":true}}}]}`
	tests := []struct {
		name, body string
		ok         bool
	}{
		{"complete", valid, true},
		{"partial", strings.Replace(valid, `"complete":true`, `"complete":false`, 1), false},
		{"missing notes", `{"format":"meetcrawl.chatgpt-meetings.v1","complete":true}`, false},
		{"stale summary", strings.Replace(valid, `"summary_status":"ready"`, `"summary_status":"unavailable"`, 1), false},
		{"missing response", strings.Replace(valid, `"response":{"test":true}`, `"response":{}`, 1), false},
		{"missing source", strings.Replace(valid, `"source":{"id":"synthetic-1","extra":"retained","response":{"test":true}}`, `"source":null`, 1), false},
		{"duplicate", strings.Replace(valid, `"id":"synthetic-2"`, `"id":"synthetic-1"`, 1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "chatgpt-meetings.json"), []byte(tt.body), 0o600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			rows, err := readChatGPT(context.Background(), root)
			if (err == nil) != tt.ok {
				t.Fatalf("readChatGPT error = %v", err)
			}
			if tt.ok && (len(rows) != 2 || !rows[0].transcript || rows[1].transcript || !strings.Contains(string(rows[0].raw), `"extra":"retained"`)) {
				t.Fatalf("unexpected records: %#v", rows)
			}
		})
	}
}
