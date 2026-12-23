package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
)

var ErrNotesSchema = errors.New("krisp invalid notes response")

type NotesClient interface {
	Notes(context.Context, string) (json.RawMessage, error)
}

func validNotesID(id string) bool {
	if id == "" || len(id) > 200 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func parseNotes(raw json.RawMessage, id string) (json.RawMessage, error) {
	var response struct {
		ID    string          `json:"id"`
		Notes json.RawMessage `json:"notes"`
	}
	if json.Unmarshal(raw, &response) != nil || response.ID != id || len(response.Notes) == 0 {
		return nil, ErrNotesSchema
	}
	if string(response.Notes) == "null" {
		return nil, nil
	}
	var notes struct {
		Blocks json.RawMessage `json:"blocks"`
	}
	if json.Unmarshal(response.Notes, &notes) != nil || len(notes.Blocks) == 0 {
		return nil, ErrNotesSchema
	}
	var blocks []json.RawMessage
	if json.Unmarshal(notes.Blocks, &blocks) != nil || blocks == nil {
		return nil, ErrNotesSchema
	}
	for _, block := range blocks {
		var obj map[string]json.RawMessage
		if json.Unmarshal(block, &obj) != nil || obj == nil {
			return nil, ErrNotesSchema
		}
	}
	return response.Notes, nil
}

func (c *LiveClient) Notes(ctx context.Context, id string) (json.RawMessage, error) {
	if !validNotesID(id) {
		return nil, ErrNotesSchema
	}
	var response json.RawMessage
	if err := c.getJSON(ctx, "/meetings/"+url.PathEscape(id)+"?fields=notes", &response); err != nil {
		return nil, err
	}
	return parseNotes(response, id)
}

func (c *FixtureClient) Notes(ctx context.Context, id string) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validNotesID(id) {
		return nil, ErrNotesSchema
	}
	for _, meeting := range c.manifest.Meetings {
		if strings.TrimSpace(meeting.ID) == id {
			raw, err := fixtureio.Read(c.manifest.Dir, "notes-"+id+".json", 1<<20)
			if err != nil {
				return nil, errors.New("krisp notes fixture unavailable")
			}
			return parseNotes(raw, id)
		}
	}
	return nil, ErrNotesSchema
}
