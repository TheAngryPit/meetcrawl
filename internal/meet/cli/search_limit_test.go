package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meet/cli"
)

func TestSearchLimitFlagsPreserveQueryAndRejectInvalidValues(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "MEETCRAWL_CONFIG"} {
		t.Setenv(key, "")
	}
	var stdout bytes.Buffer
	app := cli.App{Stdout: &stdout, Stderr: io.Discard}
	run := func(args ...string) error {
		t.Helper()
		stdout.Reset()
		return app.Run(context.Background(), args)
	}

	if err := run("init"); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(moduleRoot(t), "testdata", "fixtures", "export-file", "supported")
	if err := run("sync", "--source", "export-file", "--fixture", fixture); err != nil {
		t.Fatal(err)
	}
	if err := run("index"); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"--limit", "1", "synthetic", "standup"},
		{"synthetic", "standup", "--limit", "1"},
		{"--limit=1", "synthetic", "standup"},
		{"synthetic", "standup", "--limit=1"},
	} {
		if err := run(append([]string{"--json", "search"}, args...)...); err != nil {
			t.Fatalf("meetcrawl search %v: %v", args, err)
		}
		var result struct {
			OK     bool `json:"ok"`
			Result struct {
				Query string            `json:"query"`
				Hits  []json.RawMessage `json:"hits"`
			} `json:"result"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			t.Fatalf("decode search result %q: %v", stdout.String(), err)
		}
		if !result.OK || result.Result.Query != "synthetic standup" || len(result.Result.Hits) != 1 {
			t.Errorf("search %v returned ok=%v query=%q hits=%d; want true, %q, 1", args, result.OK, result.Result.Query, len(result.Result.Hits), "synthetic standup")
		}
	}

	for _, args := range [][]string{
		{"--limit"},
		{"synthetic", "--limit"},
		{"synthetic", "--limit="},
		{"--limit", "bad", "synthetic"},
		{"--limit=bad", "synthetic"},
		{"synthetic", "--limit", "0"},
		{"synthetic", "--limit=-2"},
	} {
		if err := run(append([]string{"--json", "search"}, args...)...); err == nil {
			t.Errorf("search %v unexpectedly succeeded", args)
		}
		var result cli.Envelope
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			t.Errorf("search %v did not return JSON error: %v (%q)", args, err, stdout.String())
			continue
		}
		if result.OK || !strings.Contains(result.Error, "--limit") {
			t.Errorf("search %v returned ok=%v error=%q; want a --limit error", args, result.OK, result.Error)
		}
	}
}
