package granolamcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Meeting contains text available to the authenticated MCP account.
type Meeting struct {
	ID, Title, Summary, Transcript string
	Start                          time.Time
	Pending                        bool
}

// ErrIncomplete indicates that the remote listing or response was incomplete.
var ErrIncomplete = errors.New("granola MCP returned an incomplete or unsupported response")

// ErrUnavailable signals failed authentication, transport, or configuration.
var ErrUnavailable = errors.New("granola MCP unavailable; check configuration and OAuth authorization")

type caller func(context.Context, string, any, any) error

// Read queries a configured Granola MCP server with cached OAuth credentials.
// Config is explicit to avoid picking up servers from the working directory.
func Read(ctx context.Context) ([]Meeting, error) {
	config := os.Getenv("GRANOLA_MCP_CONFIG")
	if !filepath.IsAbs(config) {
		return nil, ErrUnavailable
	}
	if err := validateConfig(config); err != nil {
		return nil, ErrUnavailable
	}
	temporary, err := os.CreateTemp("", "meetcrawl-granola-mcp-*.json")
	if err != nil {
		return nil, ErrUnavailable
	}
	defer os.Remove(temporary.Name())
	_, writeErr := temporary.WriteString(`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","auth":"oauth"}}}`)
	closeErr := temporary.Close()
	if writeErr != nil || closeErr != nil {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	return read(ctx, mcporter(temporary.Name()), time.Now().UTC())
}

func validateConfig(path string) error {
	invalid := errors.New("granola MCP config must contain only the Granola HTTPS server and disable imports")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return invalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return invalid
	}
	var cfg struct {
		Imports []string                              `json:"imports"`
		Servers map[string]map[string]json.RawMessage `json:"mcpServers"`
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || len(top) != 2 || top["imports"] == nil || top["mcpServers"] == nil || json.Unmarshal(raw, &cfg) != nil || cfg.Imports == nil || len(cfg.Imports) != 0 || len(cfg.Servers) != 1 {
		return invalid
	}
	server := cfg.Servers["granola"]
	var address string
	if (len(server) != 1 && len(server) != 2) || json.Unmarshal(server["url"], &address) != nil || address != "https://mcp.granola.ai/mcp" {
		return invalid
	}
	if len(server) == 2 {
		var auth string
		if json.Unmarshal(server["auth"], &auth) != nil || auth != "oauth" {
			return invalid
		}
	}
	return nil
}

func mcporter(config string) caller {
	return func(ctx context.Context, tool string, args, out any) error {
		payload, err := json.Marshal(args)
		if err != nil {
			return ErrIncomplete
		}
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "mcporter", "call", "granola."+tool, "--config", config, "--no-oauth", "--timeout", "40000", "--output", "json", "--args", string(payload))
		var stdout limitedBuffer
		cmd.Stdout = &stdout
		cmd.WaitDelay = 2 * time.Second
		if err := cmd.Run(); err != nil || stdout.exceeded {
			return ErrUnavailable
		}
		return decode(stdout.data.Bytes(), out)
	}
}

type limitedBuffer struct {
	data     bytes.Buffer
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	const limit = 8 << 20
	if len(p) > limit-b.data.Len() {
		b.exceeded = true
		return 0, errors.New("output limit")
	}
	return b.data.Write(p)
}

func decode(raw []byte, out any) error {
	if !utf8.Valid(raw) {
		return ErrIncomplete
	}
	var envelope struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ErrIncomplete
	}
	if envelope.IsError {
		return ErrIncomplete
	}
	if len(envelope.Structured) > 0 && string(envelope.Structured) != "null" {
		raw = envelope.Structured
	} else if len(envelope.Content) > 0 {
		if len(envelope.Content) != 1 || envelope.Content[0].Type != "text" {
			return ErrIncomplete
		}
		raw = []byte(envelope.Content[0].Text)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return ErrIncomplete
	}
	return nil
}

type listing struct {
	Meetings []struct {
		ID        string `json:"id"`
		Duplicate struct {
			OtherIDs []string `json:"other_ids"`
		} `json:"duplicate_recordings"`
	} `json:"meetings"`
	Cursor string `json:"next_cursor"`
	Status string `json:"completion_status"`
}
type detail struct {
	Meetings []struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Summary string `json:"summary"`
		Start   string `json:"meeting_at"`
	} `json:"meetings"`
	Omitted []json.RawMessage `json:"omitted_meetings"`
}
type transcript struct {
	Text        *string `json:"transcript"`
	Unavailable string  `json:"transcript_unavailable"`
	Truncated   *bool   `json:"truncated"`
	Next        *int    `json:"next_offset"`
	Version     string  `json:"transcript_version"`
}

func read(ctx context.Context, call caller, now time.Time) ([]Meeting, error) {
	var account struct {
		Email string `json:"email"`
	}
	if err := call(ctx, "get_account_info", map[string]any{}, &account); err != nil {
		return nil, err
	}
	email := strings.ToLower(strings.TrimSpace(account.Email))
	if email == "" {
		return nil, ErrIncomplete
	}
	ids := map[string]bool{}
	cursors := map[string]bool{}
	args := map[string]any{"from_date": now.Add(-30 * 24 * time.Hour).Format(time.RFC3339), "to_date": now.Format(time.RFC3339), "limit": 100}
	for pages := 0; ; pages++ {
		if pages >= 10000 {
			return nil, ErrIncomplete
		}
		var page listing
		if err := call(ctx, "search_meetings", args, &page); err != nil {
			return nil, err
		}
		if page.Meetings == nil || page.Status == "incomplete" || page.Status != "" && page.Status != "complete" {
			return nil, ErrIncomplete
		}
		for _, m := range page.Meetings {
			if !validID(m.ID) {
				return nil, ErrIncomplete
			}
			ids[m.ID] = true
			for _, id := range m.Duplicate.OtherIDs {
				if !validID(id) {
					return nil, ErrIncomplete
				}
				ids[id] = true
			}
		}
		if page.Cursor == "" {
			if page.Status != "complete" {
				return nil, ErrIncomplete
			}
			break
		}
		if cursors[page.Cursor] {
			return nil, ErrIncomplete
		}
		cursors[page.Cursor] = true
		args["cursor"] = page.Cursor
	}
	sorted := make([]string, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Strings(sorted)
	result := make([]Meeting, 0, len(sorted))
	for _, id := range sorted {
		var d detail
		if err := call(ctx, "get_meetings", map[string]any{"meeting_ids": []string{id}, "attachments": "none"}, &d); err != nil {
			return nil, err
		}
		if len(d.Meetings) != 1 || len(d.Omitted) != 0 || d.Meetings[0].ID != id {
			return nil, ErrIncomplete
		}
		m := d.Meetings[0]
		if !utf8.ValidString(m.Title) || !utf8.ValidString(m.Summary) {
			return nil, ErrIncomplete
		}
		var start time.Time
		if m.Start != "" {
			var err error
			start, err = time.Parse(time.RFC3339, m.Start)
			if err != nil {
				return nil, ErrIncomplete
			}
		}
		text, pending, err := readTranscript(ctx, call, id)
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256([]byte(email + "\x00" + id))
		result = append(result, Meeting{ID: fmt.Sprintf("mcp:%x", hash), Title: m.Title, Summary: m.Summary, Transcript: text, Start: start, Pending: pending})
	}
	account.Email = ""
	if err := call(ctx, "get_account_info", map[string]any{}, &account); err != nil {
		return nil, err
	}
	if strings.ToLower(strings.TrimSpace(account.Email)) != email {
		return nil, ErrIncomplete
	}
	return result, nil
}

func validID(s string) bool { return s != "" && len(s) <= 256 && !strings.ContainsAny(s, "\r\n\x00") }
func readTranscript(ctx context.Context, call caller, id string) (string, bool, error) {
	var output strings.Builder
	offset := 0
	version := ""
	for page := 0; page < 10000; page++ {
		args := map[string]any{"meeting_id": id, "offset": offset, "max_chars": 40000, "include_timestamps": true}
		if version != "" {
			args["transcript_version"] = version
		}
		var t transcript
		if err := call(ctx, "get_meeting_transcript", args, &t); err != nil {
			return "", false, err
		}
		if t.Text == nil {
			if offset != 0 {
				return "", false, ErrIncomplete
			}
			switch t.Unavailable {
			case "transcript_pending", "not_happened_yet":
				return "", true, nil
			case "transcript_deleted", "no_transcript":
				return "", false, nil
			default:
				return "", false, ErrIncomplete
			}
		}
		if t.Unavailable != "" || t.Truncated == nil || !utf8.ValidString(*t.Text) || output.Len()+len(*t.Text) > 32<<20 {
			return "", false, ErrIncomplete
		}
		if page > 0 && (version == "" || t.Version != version) {
			return "", false, ErrIncomplete
		}
		if page == 0 {
			version = t.Version
		}
		if _, err := io.WriteString(&output, *t.Text); err != nil {
			return "", false, ErrIncomplete
		}
		if !*t.Truncated {
			return output.String(), false, nil
		}
		if version == "" || t.Next == nil || *t.Next <= offset {
			return "", false, ErrIncomplete
		}
		offset = *t.Next
	}
	return "", false, ErrIncomplete
}
