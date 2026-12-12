package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/index/archive"
	"github.com/TheAngryPit/meetcrawl/internal/meet/cli"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func TestStatusWithoutIndexReportsEmptyAndLeavesDatabaseAbsent(t *testing.T) {
	app, dbPath, output := initCLI(t)
	if err := app.Run(t.Context(), []string{"--json", "status"}); err != nil {
		t.Fatalf("status: %v", err)
	}
	var status struct {
		OK     bool           `json:"ok"`
		Result archive.Status `json:"result"`
	}
	if err := json.Unmarshal(output.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.OK || status.Result != (archive.Status{DBPath: dbPath}) {
		t.Fatalf("status = %+v, want zero counts and path %q", status, dbPath)
	}
	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status created the database: stat error = %v", err)
	}
}

func TestSearchWithoutIndexReturnsIndexHintAndLeavesDatabaseAbsent(t *testing.T) {
	app, dbPath, output := initCLI(t)
	err := app.Run(t.Context(), []string{"--json", "search", "standup"})
	if err == nil || !strings.Contains(err.Error(), "run meetcrawl index") {
		t.Fatalf("search error = %v, want actionable index hint", err)
	}
	var result cli.Envelope
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatalf("search did not return JSON error: %v (%q)", err, output.String())
	}
	if result.OK || !strings.Contains(result.Error, "run meetcrawl index") {
		t.Fatalf("search JSON error = %+v", result)
	}
	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("search created the database: stat error = %v", err)
	}
}

func TestStatusAndSearchRejectCorruptIndexWithoutChangingIt(t *testing.T) {
	app, dbPath, output := initCLI(t)
	contents := []byte("not a database")
	if err := os.WriteFile(dbPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--json", "status"}, {"--json", "search", "standup"}} {
		output.Reset()
		err := app.Run(t.Context(), args)
		if err == nil {
			t.Errorf("meetcrawl %v accepted a corrupt index", args)
		}
		var result cli.Envelope
		if decodeErr := json.Unmarshal(output.Bytes(), &result); decodeErr != nil {
			t.Errorf("meetcrawl %v did not return a JSON error: %v (%q)", args, decodeErr, output.String())
		} else if result.OK || result.Error == "" {
			t.Errorf("meetcrawl %v returned JSON envelope %+v, want an error", args, result)
		}
		if got, err := os.ReadFile(dbPath); err != nil || !bytes.Equal(got, contents) {
			t.Errorf("meetcrawl %v changed the corrupt index: %q, %v", args, got, err)
		}
	}
}

func TestSearchShowsRestrictedMeetingsToOwner(t *testing.T) {
	app, dbPath, output := initCLI(t)
	store, err := archive.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	err = store.ReplaceIndex(t.Context(),
		[]archive.MeetingRecord{{MeetingID: "synthetic:restricted", BestFidelity: source.FidelityTranscript, Privacy: source.PrivacyRestricted, Fidelities: []source.Fidelity{source.FidelityTranscript}}},
		[]archive.ContentRecord{{MeetingID: "synthetic:restricted", ContentHash: "fixture", NormalizedText: "synthetic restricted fixture", Fidelity: source.FidelityTranscript}},
		time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := app.Run(t.Context(), []string{"search", "restricted"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(output.String(), "synthetic:restricted\t") {
		t.Fatalf("owner search = %q, want restricted meeting", output.String())
	}
}

func TestSearchDistinguishesUnbuiltIndexFromEmptyIndex(t *testing.T) {
	app, dbPath, output := initCLI(t)
	writer, err := archive.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	err = app.Run(t.Context(), []string{"--json", "search", "absent"})
	if err == nil || !strings.Contains(err.Error(), "run meetcrawl index") {
		t.Fatalf("search on an unbuilt index = %v, want run meetcrawl index hint", err)
	}

	writer, err = archive.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.ReplaceIndex(t.Context(), nil, nil, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := app.Run(t.Context(), []string{"search", "absent"}); err != nil {
		t.Fatalf("search after indexing an empty archive: %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("search on an empty index returned %q", output.String())
	}
}

func initCLI(t *testing.T) (cli.App, string, *bytes.Buffer) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "MEETCRAWL_CONFIG"} {
		t.Setenv(key, "")
	}
	output := new(bytes.Buffer)
	app := cli.App{Stdout: output, Stderr: io.Discard}
	if err := app.Run(t.Context(), []string{"--json", "init"}); err != nil {
		t.Fatal(err)
	}
	var initialized struct {
		Result struct {
			DBPath string `json:"db_path"`
		} `json:"result"`
	}
	if err := json.Unmarshal(output.Bytes(), &initialized); err != nil {
		t.Fatal(err)
	}
	if initialized.Result.DBPath == "" {
		t.Fatal("init did not return an index path")
	}
	output.Reset()
	return app, initialized.Result.DBPath, output
}
