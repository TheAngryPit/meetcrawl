package imports

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"unicode/utf8"
)

type chatGPTExport struct {
	Format   string            `json:"format"`
	Complete *bool             `json:"complete"`
	Notes    []json.RawMessage `json:"notes"`
}

type chatGPTNote struct {
	ID               string          `json:"id"`
	Title            string          `json:"title"`
	Summary          *string         `json:"summary"`
	SummaryStatus    string          `json:"summary_status"`
	Transcript       *string         `json:"transcript"`
	TranscriptStatus string          `json:"transcript_status"`
	Source           json.RawMessage `json:"source"`
}

func readChatGPT(ctx context.Context, root *os.Root) ([]record, error) {
	data, err := readFile(root, "chatgpt-meetings.json")
	if err != nil {
		return nil, err
	}
	var export chatGPTExport
	if !utf8.Valid(data) || json.Unmarshal(data, &export) != nil || export.Format != "meetcrawl.chatgpt-meetings.v1" || export.Complete == nil || !*export.Complete || export.Notes == nil {
		return nil, errors.New("chatgpt meetings: incomplete or unsupported export")
	}
	seen := make(map[string]bool)
	records := make([]record, 0, len(export.Notes))
	for _, raw := range export.Notes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var note chatGPTNote
		var original map[string]json.RawMessage
		if json.Unmarshal(raw, &note) != nil || strings.TrimSpace(note.ID) == "" || seen[note.ID] || json.Unmarshal(note.Source, &original) != nil || original == nil || !validChatGPTContent(note.SummaryStatus, note.Summary) || !validChatGPTContent(note.TranscriptStatus, note.Transcript) {
			return nil, errors.New("chatgpt meetings: invalid or duplicate note")
		}
		var response map[string]json.RawMessage
		if json.Unmarshal(original["response"], &response) != nil || len(response) == 0 {
			return nil, errors.New("chatgpt meetings: missing connector response")
		}
		var sourceID string
		if json.Unmarshal(original["id"], &sourceID) != nil || sourceID != note.ID {
			return nil, errors.New("chatgpt meetings: mismatched source note")
		}
		seen[note.ID] = true
		var parts []string
		if note.Summary != nil && strings.TrimSpace(*note.Summary) != "" {
			parts = append(parts, *note.Summary)
		}
		if note.Transcript != nil && strings.TrimSpace(*note.Transcript) != "" {
			parts = append(parts, *note.Transcript)
		}
		records = append(records, record{id: note.ID, title: note.Title, text: strings.Join(parts, "\n\n"), mime: "application/json", raw: append([]byte(nil), raw...), transcript: note.Transcript != nil && strings.TrimSpace(*note.Transcript) != ""})
	}
	return records, nil
}

func validChatGPTContent(status string, text *string) bool {
	switch status {
	case "ready":
		return text != nil
	case "unavailable":
		return text == nil
	default:
		return false
	}
}
