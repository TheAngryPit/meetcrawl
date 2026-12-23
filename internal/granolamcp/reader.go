package granolamcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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
	ID, Title, Summary string
	Start              time.Time
}

// ErrIncomplete indicates that the remote listing or response was incomplete.
var ErrIncomplete = errors.New("granola MCP returned an incomplete or unsupported response")

// ErrUnavailable signals failed authentication, transport, or configuration.
var ErrUnavailable = errors.New("granola MCP unavailable; check configuration and OAuth authorization")

// ErrQuota requests another run after the provider's hourly detail limit resets.
var ErrQuota = errors.New("granola MCP detail quota reached; retry after the hourly limit resets")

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
	return collect(ctx, mcporter(temporary.Name()), time.Now().UTC(), progressOps{loadProgress, saveProgress, clearProgress})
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
		ID      string          `json:"id"`
		Title   string          `json:"title"`
		Summary json.RawMessage `json:"summary"`
		Start   string          `json:"meeting_at"`
	} `json:"meetings"`
	Omitted []json.RawMessage `json:"omitted_meetings"`
}

type progressOps struct {
	load  func(string) (map[string]Meeting, error)
	save  func(string, map[string]Meeting) error
	clear func(string) error
}

func accountEmail(ctx context.Context, call caller) (string, error) {
	var account struct {
		Email string `json:"email"`
	}
	if err := call(ctx, "get_account_info", map[string]any{}, &account); err != nil {
		return "", err
	}
	email := strings.ToLower(strings.TrimSpace(account.Email))
	if email == "" {
		return "", ErrIncomplete
	}
	return email, nil
}
func sameAccount(ctx context.Context, call caller, email string) error {
	current, err := accountEmail(ctx, call)
	if err != nil {
		return err
	}
	if current != email {
		return ErrIncomplete
	}
	return nil
}
func scopeID(email string) string {
	hash := sha256.Sum256([]byte(email))
	return fmt.Sprintf("%x", hash)
}
func meetingID(email, id string) string {
	hash := sha256.Sum256([]byte(email + "\x00" + id))
	return fmt.Sprintf("mcp:%x", hash)
}
func collect(ctx context.Context, call caller, now time.Time, p progressOps) ([]Meeting, error) {
	email, err := accountEmail(ctx, call)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	cursors := map[string]bool{}
	args := map[string]any{"from_date": now.Add(-30 * 24 * time.Hour).Format(time.RFC3339), "to_date": now.Format(time.RFC3339), "limit": 100}
	for pages := 0; ; pages++ {
		if pages >= 10000 {
			return nil, ErrIncomplete
		}
		if pages > 0 {
			timer := time.NewTimer(500 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ErrUnavailable
			case <-timer.C:
			}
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
	scope := scopeID(email)
	cached, err := p.load(scope)
	if err != nil {
		return nil, ErrUnavailable
	}
	if cached == nil {
		cached = map[string]Meeting{}
	}
	valid := map[string]bool{}
	sorted := make([]string, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
		valid[meetingID(email, id)] = true
	}
	sort.Strings(sorted)
	for id, m := range cached {
		if !valid[id] || m.ID != id {
			delete(cached, id)
		}
	}
	remaining := make([]string, 0, len(sorted))
	for _, id := range sorted {
		if _, ok := cached[meetingID(email, id)]; !ok {
			remaining = append(remaining, id)
		}
	}
	save := func() error {
		if err := sameAccount(ctx, call, email); err != nil {
			return err
		}
		if err := p.save(scope, cached); err != nil {
			return ErrUnavailable
		}
		return nil
	}
	requests := 0
	for len(remaining) > 0 {
		if requests == 10 {
			if err := save(); err != nil {
				return nil, err
			}
			return nil, ErrQuota
		}
		count := min(10, len(remaining))
		batch := remaining[:count]
		var d detail
		requests++
		if err := call(ctx, "get_meetings", map[string]any{"meeting_ids": batch, "attachments": "none"}, &d); err != nil {
			if len(cached) > 0 {
				if saveErr := save(); saveErr != nil {
					return nil, saveErr
				}
			}
			return nil, err
		}
		requested := map[string]bool{}
		for _, id := range batch {
			requested[id] = true
		}
		observed := map[string]bool{}
		if d.Meetings == nil {
			return nil, ErrIncomplete
		}
		for _, m := range d.Meetings {
			if !requested[m.ID] || observed[m.ID] || m.Summary == nil || !utf8.ValidString(m.Title) {
				return nil, ErrIncomplete
			}
			var summary string
			if string(m.Summary) != "null" && json.Unmarshal(m.Summary, &summary) != nil {
				return nil, ErrIncomplete
			}
			if !utf8.ValidString(summary) {
				return nil, ErrIncomplete
			}
			var start time.Time
			if m.Start != "" {
				start, err = time.Parse(time.RFC3339, m.Start)
				if err != nil {
					return nil, ErrIncomplete
				}
			}
			key := meetingID(email, m.ID)
			cached[key] = Meeting{ID: key, Title: m.Title, Summary: summary, Start: start}
			observed[m.ID] = true
		}
		omitted := make([]string, 0, len(d.Omitted))
		for _, raw := range d.Omitted {
			var id string
			if json.Unmarshal(raw, &id) != nil {
				var object struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(raw, &object) != nil {
					return nil, ErrIncomplete
				}
				id = object.ID
			}
			if !requested[id] || observed[id] {
				return nil, ErrIncomplete
			}
			observed[id] = true
			omitted = append(omitted, id)
		}
		if len(observed) != len(requested) || len(d.Meetings) == 0 {
			return nil, ErrIncomplete
		}
		remaining = append(omitted, remaining[count:]...)
		if err := save(); err != nil {
			return nil, err
		}
	}
	if err := sameAccount(ctx, call, email); err != nil {
		return nil, err
	}
	result := make([]Meeting, 0, len(sorted))
	for _, id := range sorted {
		result = append(result, cached[meetingID(email, id)])
	}
	if err := p.clear(scope); err != nil {
		return nil, ErrUnavailable
	}
	return result, nil
}

func validID(s string) bool { return s != "" && len(s) <= 256 && !strings.ContainsAny(s, "\r\n\x00") }
