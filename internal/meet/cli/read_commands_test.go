package cli_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/index/archive"
	"github.com/TheAngryPit/meetcrawl/internal/meet/cli"
	ckstore "github.com/openclaw/crawlkit/store"
)

func TestStatusOnFreshHomeDoesNotCreateIndex(t *testing.T) {
	home := readCommandHome(t)
	var status archive.Status
	runReadCommand(t, &status, "status")
	if status.DBPath == "" || status.Meetings != 0 || status.Contents != 0 || status.Sources != 0 {
		t.Fatalf("fresh status = %+v, want database path and zero counts", status)
	}
	if _, err := os.Stat(status.DBPath); !os.IsNotExist(err) {
		t.Errorf("status created index %s (stat error %v)", status.DBPath, err)
	}
	if err := filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Name() == "reads.db" {
			t.Errorf("status created %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchRequiresCompletedIndex(t *testing.T) {
	readCommandHome(t)
	var status archive.Status
	runReadCommand(t, &status, "status")
	wantReadError(t, "meetcrawl index", "search", "standup")
	if _, err := os.Stat(status.DBPath); !os.IsNotExist(err) {
		t.Fatalf("search created an index: %v", err)
	}

	store, err := archive.Open(t.Context(), status.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	wantReadError(t, "meetcrawl index", "search", "standup")
	runReadCommand(t, nil, "sync", "--source", "export-file", "--fixture", filepath.Join(moduleRoot(t), "testdata", "fixtures", "export-file", "supported"))
	runReadCommand(t, nil, "index")
	var result struct{ Hits []archive.SearchHit }
	runReadCommand(t, &result, "search", "absentword")
	if len(result.Hits) != 0 {
		t.Errorf("unmatched query returned %d hits", len(result.Hits))
	}
}

func wantReadError(t *testing.T, reason string, args ...string) {
	t.Helper()
	var out bytes.Buffer
	app := cli.App{Stdout: &out, Stderr: io.Discard}
	err := app.Run(t.Context(), append([]string{"--json"}, args...))
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Errorf("%v: want an error containing %q, got %v", args, reason, err)
		return
	}
	var response cli.Envelope
	if json.Unmarshal(out.Bytes(), &response) != nil || response.OK || response.Error != err.Error() {
		t.Errorf("%v: want the same error in JSON, got %q", args, out.String())
	}
}

func TestOwnerSearchParsesLimitEqualsAndLogsOnlyQueryHash(t *testing.T) {
	readCommandHome(t)
	var paths struct {
		Config string `json:"config_path"`
		Index  string `json:"db_path"`
		Reads  string `json:"reads_db"`
	}
	runReadCommand(t, &paths, "init")
	config, err := os.ReadFile(paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	restricted := strings.Replace(string(config), "rules = []", `rules = [{source = "export-file", class = "restricted"}]`, 1)
	if restricted == string(config) {
		t.Fatal("default privacy rules entry was not found")
	}
	if err := os.WriteFile(paths.Config, []byte(restricted), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(moduleRoot(t), "testdata", "fixtures", "export-file", "supported")
	runReadCommand(t, nil, "sync", "--source", "export-file", "--fixture", fixture)
	runReadCommand(t, nil, "index")
	before, err := os.ReadFile(paths.Index)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--limit"}, {"--limit="}, {"--limit", "-3"}, {"--limit", "0"},
		{"--limit=abc"}, {"--limit=9999999999999999999999999"},
	} {
		wantReadError(t, "--limit", append([]string{"search", "standup"}, args...)...)
	}
	var meetingID string
	for _, args := range [][]string{{"search", "standup", "--limit", "1"}, {"search", "--limit=1", "standup"}} {
		var result struct {
			Query string              `json:"query"`
			Hits  []archive.SearchHit `json:"hits"`
		}
		runReadCommand(t, &result, args...)
		if result.Query != "standup" || len(result.Hits) != 1 {
			t.Errorf("%v returned query %q and %d hits, want standup and one restricted owner result", args, result.Query, len(result.Hits))
			continue
		}
		if meetingID != "" && meetingID != result.Hits[0].MeetingID {
			t.Errorf("%v returned a different meeting", args)
		}
		meetingID = result.Hits[0].MeetingID
	}
	after, err := os.ReadFile(paths.Index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("CLI search changed the index database")
	}
	log, err := ckstore.OpenReadOnly(t.Context(), paths.Reads)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	hash := sha256.Sum256([]byte("standup"))
	var total, matching int
	err = log.DB().QueryRowContext(t.Context(), `
select count(*), count(*) filter (where surface = 'cli' and tool = 'search' and query_hash = ?)
from read_log`, hex.EncodeToString(hash[:])).Scan(&total, &matching)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || matching != 2 {
		t.Errorf("read_log has %d rows, %d matching, want two CLI search query hashes", total, matching)
	}
}

func readCommandHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "MEETCRAWL_CONFIG"} {
		t.Setenv(key, "")
	}
	return home
}

func runReadCommand(t *testing.T, result any, args ...string) {
	t.Helper()
	var stdout bytes.Buffer
	app := cli.App{Stdout: &stdout, Stderr: io.Discard}
	if err := app.Run(t.Context(), append([]string{"--json"}, args...)); err != nil {
		t.Fatalf("meetcrawl %v: %v", args, err)
	}
	envelope := struct {
		OK     bool `json:"ok"`
		Result any  `json:"result"`
	}{Result: result}
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil || !envelope.OK {
		t.Fatalf("meetcrawl %v: %s (%v)", args, stdout.String(), err)
	}
}
