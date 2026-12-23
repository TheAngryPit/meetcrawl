package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
)

var ErrAudioSchema = errors.New("pocket invalid audio response")

// ParseAudioURL accepts the field names used by public Pocket clients. The
// provider documentation currently leaves the successful data schema opaque.
func ParseAudioURL(raw []byte) (string, error) {
	var response struct {
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &response) != nil || response.Success == nil || !*response.Success || len(response.Data) == 0 {
		return "", ErrAudioSchema
	}
	if string(response.Data) == "null" {
		return "", nil
	}
	var data struct {
		URL        string `json:"url"`
		AudioURL   string `json:"audio_url"`
		AudioCamel string `json:"audioUrl"`
	}
	if json.Unmarshal(response.Data, &data) != nil {
		return "", ErrAudioSchema
	}
	var location string
	for _, candidate := range []string{data.URL, data.AudioURL, data.AudioCamel} {
		if candidate == "" {
			continue
		}
		if location != "" && location != candidate {
			return "", ErrAudioSchema
		}
		location = candidate
	}
	if strings.TrimSpace(location) == "" {
		return "", ErrAudioSchema
	}
	return location, nil
}

func (c *LiveClient) AudioURL(ctx context.Context, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", errors.New("pocket recording id required")
	}
	raw, err := c.getRaw(ctx, "/public/recordings/"+url.PathEscape(id)+"/audio-url")
	if err != nil {
		return "", err
	}
	return ParseAudioURL(raw)
}

func (c *FixtureClient) AudioURL(ctx context.Context, id string) (string, error) {
	_ = ctx
	raw, err := fixtureio.Read(c.manifest.Dir, "audio-"+id+".json", 1<<20)
	if err != nil {
		return "", errors.New("pocket audio fixture unavailable")
	}
	return ParseAudioURL(raw)
}
