package granolamcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stub(t *testing.T, status string) caller {
	t.Helper()
	return func(_ context.Context, tool string, args, out any) error {
		var x any
		switch tool {
		case "get_account_info":
			x = map[string]any{"email": "Synthetic@Example.test"}
		case "search_meetings":
			if status == "incomplete" {
				x = map[string]any{"meetings": []any{}, "completion_status": "incomplete"}
				break
			}
			a := args.(map[string]any)
			if a["cursor"] == nil {
				x = map[string]any{"meetings": []any{}, "next_cursor": "next"}
			} else {
				x = map[string]any{"meetings": []any{map[string]any{"id": "a", "duplicate_recordings": map[string]any{"other_ids": []string{"b"}}}}, "completion_status": "complete"}
			}
		case "get_meetings":
			id := args.(map[string]any)["meeting_ids"].([]string)[0]
			x = map[string]any{"meetings": []any{map[string]any{"id": id, "title": "Synthetic", "summary": "summary", "meeting_at": "2026-01-03T00:00:00Z", "private_notes": "secret", "url": "https://secret"}}}
		case "get_meeting_transcript":
			a := args.(map[string]any)
			if status == "pending" {
				x = map[string]any{"transcript": nil, "transcript_unavailable": "transcript_pending"}
				break
			}
			if status == "none" {
				x = map[string]any{"transcript": nil, "transcript_unavailable": "no_transcript"}
				break
			}
			if a["offset"] == 0 {
				x = map[string]any{"transcript": "Hello ", "truncated": true, "next_offset": 6, "transcript_version": "v1"}
			} else {
				version := "v1"
				if status == "changed" {
					version = "v2"
				}
				x = map[string]any{"transcript": "world", "truncated": false, "transcript_version": version}
			}
		default:
			t.Fatalf("unexpected method %s", tool)
		}
		raw, _ := json.Marshal(x)
		return json.Unmarshal(raw, out)
	}
}
func TestReadSynthetic(t *testing.T) {
	now := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	rows, err := read(t.Context(), stub(t, "ok"), now)
	if err != nil || len(rows) != 2 || rows[0].ID == rows[1].ID || rows[0].Transcript != "Hello world" || strings.Contains(fmt.Sprint(rows), "secret") {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	again, err := read(t.Context(), stub(t, "ok"), now)
	if err != nil || rows[0].ID != again[0].ID {
		t.Fatal("identity is unstable")
	}
	for _, tc := range []struct {
		status       string
		bad, pending bool
	}{{"incomplete", true, false}, {"changed", true, false}, {"pending", false, true}, {"none", false, false}} {
		rows, err := read(t.Context(), stub(t, tc.status), now)
		if tc.bad {
			if !errors.Is(err, ErrIncomplete) {
				t.Fatalf("%s: %v", tc.status, err)
			}
			continue
		}
		if err != nil || len(rows) != 2 || rows[0].Pending != tc.pending {
			t.Fatalf("%s: %+v %v", tc.status, rows, err)
		}
	}
}
func TestConfigStrict(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		value string
		good  bool
	}{
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`, true},
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","auth":"oauth"}}}`, true},
		{`{"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`, false},
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","command":"evil"}}}`, false},
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://example.test/mcp"}}}`, false},
	} {
		if err := os.WriteFile(p, []byte(tc.value), 0600); err != nil {
			t.Fatal(err)
		}
		if (validateConfig(p) == nil) != tc.good {
			t.Fatalf("unexpected config result for %s", tc.value)
		}
	}
}
func TestDecode(t *testing.T) {
	for _, s := range []string{`{"email":"fixture"}`, `{"structuredContent":{"email":"fixture"}}`, `{"content":[{"type":"text","text":"{\"email\":\"fixture\"}"}]}`} {
		var v struct {
			Email string `json:"email"`
		}
		if err := decode([]byte(s), &v); err != nil || v.Email != "fixture" {
			t.Fatalf("%s %+v %v", s, v, err)
		}
	}
	var out any
	if !errors.Is(decode([]byte(`{"isError":true}`), &out), ErrIncomplete) {
		t.Fatal("accepted error")
	}
}

func TestMCPorterCachedOAuthSynthetic(t *testing.T) {
	binary, err := exec.LookPath("mcporter")
	if err != nil {
		t.Skip("mcporter unavailable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	const token = "synthetic-test-token"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "synthetic", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "get_account_info", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": `{"email":"synthetic@example.test"}`}}}
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unsupported"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	cfg := filepath.Join(home, "mcporter.json")
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf(`{"imports":[],"mcpServers":{"granola":{"url":%q,"auth":"oauth"}}}`, server.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	tokens := filepath.Join(home, "tokens.json")
	if err := os.WriteFile(tokens, []byte(`{"tokens":{"access_token":"synthetic-test-token","token_type":"Bearer"},"clientInfo":{"client_id":"synthetic-client"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	seed := exec.CommandContext(ctx, binary, "vault", "set", "granola", "--config", cfg, "--tokens-file", tokens)
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	isolatedCfg := filepath.Join(home, "isolated.json")
	if err := os.WriteFile(isolatedCfg, []byte(fmt.Sprintf(`{"imports":[],"mcpServers":{"granola":{"url":%q,"auth":"oauth"}}}`, server.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Email string `json:"email"`
	}
	if err := mcporter(isolatedCfg)(ctx, "get_account_info", map[string]any{}, &got); err != nil || got.Email != "synthetic@example.test" {
		t.Fatalf("call %v %+v", err, got)
	}
}

func TestRejectsIncompleteListingsAndTranscriptPages(t *testing.T) {
	now := time.Now()
	for _, scenario := range []string{"missing-status", "repeated-cursor", "missing-id", "missing-version", "bad-offset", "unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			base := stub(t, "ok")
			fake := func(ctx context.Context, tool string, args, out any) error {
				if tool == "search_meetings" {
					switch scenario {
					case "missing-status":
						return decode([]byte(`{"meetings":[]}`), out)
					case "repeated-cursor":
						return decode([]byte(`{"meetings":[],"next_cursor":"same"}`), out)
					case "missing-id":
						return decode([]byte(`{"meetings":[{}],"completion_status":"complete"}`), out)
					case "unavailable":
						return ErrUnavailable
					}
				}
				if tool == "get_meeting_transcript" {
					switch scenario {
					case "missing-version":
						return decode([]byte(`{"transcript":"prefix","truncated":true,"next_offset":2}`), out)
					case "bad-offset":
						return decode([]byte(`{"transcript":"prefix","truncated":true,"next_offset":0,"transcript_version":"v1"}`), out)
					}
				}
				return base(ctx, tool, args, out)
			}
			rows, err := read(t.Context(), fake, now)
			expected := ErrIncomplete
			if scenario == "unavailable" {
				expected = ErrUnavailable
			}
			if !errors.Is(err, expected) || len(rows) != 0 {
				t.Fatalf("rows=%v err=%v", rows, err)
			}
		})
	}
}

func TestReadEndToEndSyntheticCommand(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "mcporter.json")
	if err := os.WriteFile(config, []byte(`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$2" in
 granola.get_account_info) printf '%s' '{"email":"synthetic@example.test"}' ;;
 granola.search_meetings) printf '%s' '{"meetings":[{"id":"one"}],"completion_status":"complete"}' ;;
 granola.get_meetings) printf '%s' '{"meetings":[{"id":"one","title":"Synthetic","summary":"summary"}]}' ;;
 granola.get_meeting_transcript) printf '%s' '{"transcript":"transcript","truncated":false}' ;;
 *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "mcporter"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GRANOLA_MCP_CONFIG", config)
	got, err := Read(t.Context())
	if err != nil || len(got) != 1 || got[0].Summary != "summary" || got[0].Transcript != "transcript" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAccountChangeAbortsObservation(t *testing.T) {
	base := stub(t, "ok")
	calls := 0
	changed := func(ctx context.Context, tool string, args, out any) error {
		if tool == "get_account_info" {
			calls++
			if calls > 1 {
				return decode([]byte(`{"email":"second@example.test"}`), out)
			}
		}
		return base(ctx, tool, args, out)
	}
	if rows, err := read(t.Context(), changed, time.Now()); !errors.Is(err, ErrIncomplete) || len(rows) > 0 {
		t.Fatal("mixed accounts accepted")
	}
}
