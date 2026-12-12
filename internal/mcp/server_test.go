package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	gconfig "github.com/TheAngryPit/meetcrawl/internal/gmeet/config"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/sync"
	"github.com/TheAngryPit/meetcrawl/internal/index/archive"
	"github.com/TheAngryPit/meetcrawl/internal/index/build"
	"github.com/TheAngryPit/meetcrawl/internal/index/privacy"
	"github.com/TheAngryPit/meetcrawl/internal/index/reads"
	mconfig "github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	wconfig "github.com/TheAngryPit/meetcrawl/internal/whisp/config"
	wsync "github.com/TheAngryPit/meetcrawl/internal/whisp/sync"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	ckstore "github.com/openclaw/crawlkit/store"
	"github.com/pelletier/go-toml/v2"
)

const runAsMCPServer = "MEETCRAWL_RUN_MCP_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(runAsMCPServer) != "" {
		cfgPath := os.Getenv("MEETCRAWL_TEST_CONFIG")
		if cfgPath == "" {
			os.Exit(2)
		}
		if err := Run(context.Background(), Options{ConfigPath: cfgPath}); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func TestStdioMCPSearchAndReadLog(t *testing.T) {
	if testing.Short() {
		t.Skip("stdio MCP subprocess test")
	}
	cfgPath, readsPath, restrictedID := setupIndexedFixtures(t)
	before := countReadLog(t, readsPath)

	cmd := mcpServerCommand(t, cfgPath)
	ctx := context.Background()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "meetcrawl-test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"search_meetings", "get_meeting", "list_meetings"} {
		if !names[want] {
			t.Fatalf("tools/list missing %q; got %v", want, names)
		}
	}

	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "search_meetings",
		Arguments: map[string]any{"query": "reuniao", "limit": 10},
	})
	if err != nil {
		t.Fatalf("search_meetings: %v", err)
	}
	text := textFromResult(t, res)
	if !strings.HasPrefix(text, UntrustedPrefix) {
		t.Fatalf("missing untrusted prefix in:\n%s", text)
	}

	hidden, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "search_meetings",
		Arguments: map[string]any{"query": "Synthetic standup transcript", "limit": 10},
	})
	if err != nil {
		t.Fatalf("search restricted: %v", err)
	}
	hiddenText := textFromResult(t, hidden)
	if strings.Contains(hiddenText, restrictedID) {
		t.Fatalf("restricted meeting leaked in search:\n%s", hiddenText)
	}

	after := countReadLog(t, readsPath)
	if after-before != 2 {
		t.Fatalf("read_log rows added = %d, want 2 (one per search_meetings call)", after-before)
	}
}

func TestStdioMCPRefusedCallsAreLogged(t *testing.T) {
	if testing.Short() {
		t.Skip("stdio MCP subprocess test")
	}
	cfgPath, readsPath, restrictedID := setupIndexedFixtures(t)
	before := countReadLog(t, readsPath)

	ctx := context.Background()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "meetcrawl-test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: mcpServerCommand(t, cfgPath)}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	calls := []sdkmcp.CallToolParams{
		{Name: "search_meetings", Arguments: map[string]any{"query": "   "}},
		{Name: "get_meeting", Arguments: map[string]any{"meeting_id": restrictedID}},
		{Name: "get_meeting", Arguments: map[string]any{"meeting_id": "missing"}},
		{Name: "search_meetings", Arguments: map[string]any{}},
		{Name: "search_meetings", Arguments: map[string]any{"query": 42}},
		{Name: "get_meeting", Arguments: map[string]any{}},
		{Name: "list_meetings", Arguments: map[string]any{"limit": "invalid"}},
	}
	for _, call := range calls {
		beforeCall := countReadLog(t, readsPath)
		res, err := session.CallTool(ctx, &call)
		if err != nil {
			t.Fatalf("%s: %v", call.Name, err)
		}
		text := textFromResult(t, res)
		if !res.IsError {
			t.Errorf("%s: want a tool error, got %q", call.Name, text)
		}
		if !strings.HasPrefix(text, UntrustedPrefix+"\n") {
			t.Errorf("%s: unprefixed tool error %q", call.Name, text)
		}
		if added := countReadLog(t, readsPath) - beforeCall; added != 1 {
			t.Errorf("%s: added %d read_log rows, want 1", call.Name, added)
		}
	}

	if added := countReadLog(t, readsPath) - before; added != len(calls) {
		t.Fatalf("read_log rows added = %d, want %d (one per call, refused ones included)", added, len(calls))
	}
}

func TestStdioMCPMeetingResponseSize(t *testing.T) {
	if testing.Short() {
		t.Skip("stdio MCP subprocess test")
	}
	ctx := context.Background()
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.toml")
	cfg := mconfig.Config{
		Version:     1,
		DBPath:      filepath.Join(root, "meetcrawl.db"),
		ReadsDBPath: filepath.Join(root, "reads.db"),
	}
	if err := mconfig.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	index, err := archive.Open(ctx, cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = index.Close() })

	const finalMarker = "Synthetic end marker"
	var meetings []archive.MeetingRecord
	var contents []archive.ContentRecord
	cases := []struct {
		id   string
		body string
	}{
		{"small", "Synthetic small reunião"},
		{"medium", strings.Repeat("Synthetic payload text ", 6900) + finalMarker},
		{"large", strings.Repeat("Synthetic reunião 中 <\n", 25000) + finalMarker},
	}
	for _, tc := range cases {
		meetings = append(meetings, archive.MeetingRecord{
			MeetingID: tc.id, BestFidelity: source.FidelityTranscript, Privacy: source.PrivacyPrivate,
		})
		sum := sha256.Sum256([]byte(tc.body))
		contents = append(contents, archive.ContentRecord{
			MeetingID: tc.id, ContentHash: hex.EncodeToString(sum[:]),
			NormalizedText: tc.body, Fidelity: source.FidelityTranscript,
		})
	}
	if err := index.ReplaceIndex(ctx, meetings, contents, time.Now()); err != nil {
		t.Fatal(err)
	}

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "meetcrawl-test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: mcpServerCommand(t, cfgPath)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	for i, tc := range cases {
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: "get_meeting", Arguments: map[string]any{"meeting_id": tc.id},
		})
		if err != nil {
			t.Fatal(err)
		}
		body := textFromResult(t, res)
		if res.IsError || !strings.HasPrefix(body, UntrustedPrefix+"\n") {
			t.Fatalf("%s: want successful prefixed result", tc.id)
		}
		wire, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if len(wire) > 256*1024 {
			t.Errorf("%s: encoded result has %d bytes, cap is 256 KiB", tc.id, len(wire))
		}
		if !utf8.ValidString(body) || strings.ContainsRune(body, utf8.RuneError) {
			t.Errorf("%s: response split a UTF-8 character", tc.id)
		}
		switch tc.id {
		case "small":
			if res.StructuredContent == nil || !strings.Contains(string(wire), tc.body) {
				t.Error("small response lost structured content")
			}
		case "medium":
			if res.StructuredContent != nil || !strings.Contains(body, tc.body) {
				t.Error("medium response must keep the full text in one representation")
			}
		case "large":
			if len(wire) < 255*1024 || !strings.Contains(body, "[truncated: response size cap]") ||
				!strings.Contains(body, "Synthetic reunião") || strings.Contains(string(wire), finalMarker) {
				t.Error("large response must fill the available space with a labeled preview")
			}
		}

		logStore, err := ckstore.OpenReadOnly(ctx, cfg.ReadsDBPath)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		err = logStore.DB().QueryRowContext(ctx, `
select count(*) from read_log
where surface = 'mcp' and client_name = 'untrusted:meetcrawl-test-client'
and tool = 'get_meeting' and meeting_id = ? and artifact_id = ?
and length(query_hash) = 64 and query_hash not glob '*[^0-9a-f]*'
`, tc.id, contents[i].ContentHash).Scan(&count)
		_ = logStore.Close()
		if err != nil || count != 1 {
			t.Errorf("%s: matching audit rows=%d, error=%v", tc.id, count, err)
		}
	}
	if got := countReadLog(t, cfg.ReadsDBPath); got != len(cases) {
		t.Errorf("logged %d calls, want %d", got, len(cases))
	}
}

func countReadLog(t *testing.T, path string) int {
	t.Helper()
	store, err := ckstore.OpenReadOnly(context.Background(), path)
	if err != nil {
		t.Fatalf("open read_log: %v", err)
	}
	defer store.Close()
	var count int
	if err := store.DB().QueryRowContext(context.Background(), `select count(*) from read_log`).Scan(&count); err != nil {
		t.Fatalf("count read_log: %v", err)
	}
	return count
}

func textFromResult(t *testing.T, res *sdkmcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("empty tool content")
	}
	tc, ok := res.Content[0].(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("content type %T, want TextContent", res.Content[0])
	}
	return tc.Text
}

func mcpServerCommand(t *testing.T, configPath string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$", "-test.v")
	cmd.Env = append(os.Environ(),
		runAsMCPServer+"=1",
		"MEETCRAWL_TEST_CONFIG="+configPath,
	)
	return cmd
}

func setupIndexedFixtures(t *testing.T) (configPath, readsPath, restrictedMeetingID string) {
	t.Helper()
	root := t.TempDir()
	repoRoot := mustRepoRoot(t)

	whispDB := filepath.Join(root, "whispcrawl.db")
	sourceDB := filepath.Join(root, "openwhispr", "transcriptions.db")
	copyOpenWhisprFixture(t, repoRoot, sourceDB)
	whispCfg := wconfig.Config{
		Version:  1,
		DBPath:   whispDB,
		CacheDir: filepath.Join(root, "whisp-cache"),
		LogDir:   filepath.Join(root, "whisp-logs"),
	}
	if _, err := wsync.Run(context.Background(), whispCfg, wsync.Options{
		SourceDB:       sourceDB,
		CrawlerVersion: "whispcrawl-test",
	}); err != nil {
		t.Fatalf("whisp sync: %v", err)
	}

	gmeetDB := filepath.Join(root, "gmeetcrawl.db")
	fixtureDir := filepath.Join(repoRoot, "testdata", "fixtures", "gdrive", "supported")
	gmeetCfg := gconfig.Config{
		Version:  1,
		DBPath:   gmeetDB,
		CacheDir: filepath.Join(root, "gmeet-cache"),
		LogDir:   filepath.Join(root, "gmeet-logs"),
	}
	if _, err := sync.Run(context.Background(), gmeetCfg, sync.Options{
		FixtureDir:     fixtureDir,
		CrawlerVersion: "gmeetcrawl-test",
	}); err != nil {
		t.Fatalf("gmeet sync: %v", err)
	}

	indexDB := filepath.Join(root, "meetcrawl.db")
	readsPath = filepath.Join(root, "reads.db")
	if err := reads.EnsureSchema(context.Background(), readsPath); err != nil {
		t.Fatalf("reads schema: %v", err)
	}
	if _, err := build.Run(context.Background(), build.Options{
		IndexDBPath: indexDB,
		Privacy: privacy.Config{
			Rules: []privacy.Rule{
				{CalendarICal: "cal-synthetic-001", Class: "restricted"},
			},
		},
		Sources: []build.SourceArchive{
			{Kind: source.KindOpenWhispr, Path: whispDB},
			{Kind: source.KindGMeetGemini, Path: gmeetDB},
		},
	}); err != nil {
		t.Fatalf("index: %v", err)
	}

	restrictedMeetingID = calendarMeetingID(t, "cal-synthetic-001", "2026-01-15T14:00:00Z")

	cfg := mconfig.Config{
		Version:      1,
		DBPath:       indexDB,
		ReadsDBPath:  readsPath,
		WhispcrawlDB: whispDB,
		GmeetcrawlDB: gmeetDB,
	}
	configPath = filepath.Join(root, "config.toml")
	body, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(configPath, body, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return configPath, readsPath, restrictedMeetingID
}

func copyOpenWhisprFixture(t *testing.T, repoRoot, dst string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "fixtures", "openwhispr", "supported", "transcriptions.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func calendarMeetingID(t *testing.T, icalUID, start string) string {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, start)
	if err != nil {
		t.Fatal(err)
	}
	payload := icalUID + "|" + ts.UTC().Format(time.RFC3339)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func mustRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
