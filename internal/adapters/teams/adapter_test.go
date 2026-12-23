package teams

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	_ "modernc.org/sqlite"
)

type fakeSecret struct{}

func (fakeSecret) Resolve(context.Context, string) (string, error) { return "synthetic-token", nil }

func TestFixtureSyncAndRecording(t *testing.T) {
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), FixtureDir: "../../../testdata/fixtures/teams/supported"}
	out, err := a.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.Code != source.OutcomeOK || len(out.Artifacts) != 1 || !strings.Contains(out.Artifacts[0].NormalizedText, "teamssynthetic") {
		t.Fatalf("unexpected result %+v", out)
	}
	report, err := a.SyncFiles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Captured != 1 || report.State != "complete" {
		t.Fatalf("unexpected files %+v", report)
	}
	db, err := sql.Open("sqlite", a.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var vtt string
	if err = db.QueryRow("select content from originals").Scan(&vtt); err != nil || !strings.Contains(vtt, "teamssynthetic") {
		t.Fatalf("original %q %v", vtt, err)
	}
	var n int
	if err = db.QueryRow("select count(*) from file_captures").Scan(&n); err != nil || n != 1 {
		t.Fatalf("file captures %d %v", n, err)
	}
}

func TestUnsupportedFixtureLeavesArchiveUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	a := Adapter{DBPath: path, FixtureDir: "../../../testdata/fixtures/teams/unsupported", MeetingIDs: []string{"synthetic-meeting"}}
	out, err := a.Sync(context.Background())
	if err == nil || out.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestGraphPaginationRejectsForeignOriginAndRedirect(t *testing.T) {
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Header.Get("Authorization") != "Bearer synthetic-token" {
			t.Error("missing auth")
		}
		if strings.HasSuffix(r.URL.Path, "/transcripts") {
			json.NewEncoder(w).Encode(map[string]any{"value": []any{}, "@odata.nextLink": "https://attacker.invalid/me/onlineMeetings/m/transcripts?token=x"})
			return
		}
		http.Redirect(w, r, "https://attacker.invalid/data", http.StatusFound)
	}))
	defer srv.Close()
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), MeetingIDs: []string{"m"}, Secrets: fakeSecret{}, TokenRef: "synthetic", client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, endpoint: srv.URL}
	_, err := a.Sync(context.Background())
	if err == nil || count != 1 {
		t.Fatalf("err=%v count=%d", err, count)
	}
	g, err := a.graph(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, _, status, err := g.content(context.Background(), "m", "recordings", "r")
	if body != nil {
		body.Close()
	}
	if err != nil || status != 302 {
		t.Fatalf("redirect status=%d err=%v", status, err)
	}
}

func TestGraphContentAndPagination(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/transcripts") && r.URL.Query().Get("page") == "":
			json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]string{"id": "t1"}}, "@odata.nextLink": srv.URL + r.URL.Path + "?page=2"})
		case strings.HasSuffix(r.URL.Path, "/transcripts"):
			json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]string{"id": "t2"}}})
		case strings.HasSuffix(r.URL.Path, "/content"):
			io.WriteString(w, "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nteamssynthetic\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), MeetingIDs: []string{"m"}, Secrets: fakeSecret{}, TokenRef: "synthetic", client: srv.Client(), endpoint: srv.URL}
	out, err := a.Sync(context.Background())
	if err != nil || len(out.Artifacts) != 2 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestEmptyMeetingCountAndRevisions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meetings.json")
	write := func(text string) {
		t.Helper()
		payload := map[string]any{"meetings": map[string]any{"a": map[string]any{"transcripts": []any{map[string]string{"id": "one", "vtt": "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n" + text + "\n"}}, "recordings": []any{}}, "b": map[string]any{"transcripts": []any{}, "recordings": []any{}}}}
		b, _ := json.Marshal(payload)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("first synthetic")
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "db"), FixtureDir: dir}
	out, err := a.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.Capture.Captured != 1 || out.Capture.NoTranscript != 1 || out.Capture.Listed != 2 {
		t.Fatalf("counts %+v", out.Capture)
	}
	write("second synthetic")
	if _, err = a.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", a.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var originals, revisions int
	if err = db.QueryRow("select count(*) from originals").Scan(&originals); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("select count(*) from artifact_revisions").Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if originals != 2 || revisions != 1 {
		t.Fatalf("originals %d revisions %d", originals, revisions)
	}
}

func TestFixtureUnknownSchemaAndEmptyTokenRef(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "meetings.json"), []byte(`{"meetings":{"m":{"transcripts":null}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "db"), FixtureDir: dir}
	out, err := a.Sync(context.Background())
	if err == nil || out.Code != source.OutcomeUnsupportedSchema {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	a = Adapter{DBPath: filepath.Join(t.TempDir(), "db"), MeetingIDs: []string{"m"}, Secrets: fakeSecret{}}
	if _, err = a.Sync(context.Background()); err == nil {
		t.Fatal("empty secret reference accepted")
	}
}

func TestListingFailureDoesNotReplaceArchive(t *testing.T) {
	a := Adapter{DBPath: filepath.Join(t.TempDir(), "archive.db"), FixtureDir: "../../../testdata/fixtures/teams/supported"}
	if _, err := a.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"value":[{"id":"duplicate"},{"id":"duplicate"}]}`)
	}))
	defer srv.Close()
	a.FixtureDir = ""
	a.MeetingIDs = []string{"m"}
	a.Secrets = fakeSecret{}
	a.TokenRef = "synthetic"
	a.client = srv.Client()
	a.endpoint = srv.URL
	if _, err := a.Sync(context.Background()); err == nil {
		t.Fatal("duplicate accepted")
	}
	db, err := sql.Open("sqlite", a.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err = db.QueryRow("select normalized_text from artifacts").Scan(&value); err != nil || !strings.Contains(value, "teamssynthetic") {
		t.Fatalf("value=%q err=%v", value, err)
	}
}

func TestAttributionFallbackAndDeniedAccess(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		retry      bool
	}{{"unattributed", "SpeakerAttributionNotAllowed", true}, {"disabled", "GraphAccessToTranscriptsDisabled", false}, {"generic", "Forbidden", false}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/transcripts") {
					io.WriteString(w, `{"value":[{"id":"t"}]}`)
					return
				}
				calls++
				if r.Header.Get("Accept") == "application/vnd.microsoft.graph.transcript+text" {
					w.Header().Set("Content-Type", "application/vnd.microsoft.graph.transcript+text")
					io.WriteString(w, "00:00:01.000 --> 00:00:02.000\nsynthetic unattributed\n")
					return
				}
				w.WriteHeader(403)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"innerError": map[string]string{"code": tc.code}}})
			}))
			defer srv.Close()
			a := Adapter{DBPath: filepath.Join(t.TempDir(), "db"), MeetingIDs: []string{"m"}, Secrets: fakeSecret{}, TokenRef: "synthetic", client: srv.Client(), endpoint: srv.URL}
			out, err := a.Sync(context.Background())
			if !tc.retry {
				if err == nil || calls != 1 {
					t.Fatalf("err=%v calls=%d", err, calls)
				}
				return
			}
			if err != nil || calls != 2 || !strings.Contains(out.Artifacts[0].NormalizedText, "synthetic unattributed") {
				t.Fatalf("out=%+v err=%v calls=%d", out, err, calls)
			}
			db, err := sql.Open("sqlite", a.DBPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var typ, body string
			if err = db.QueryRow("select content_type,content from originals").Scan(&typ, &body); err != nil || typ != "text/plain" || body != "00:00:01.000 --> 00:00:02.000\nsynthetic unattributed\n" {
				t.Fatalf("typ=%q body=%q err=%v", typ, body, err)
			}
			if _, err = db.Exec("create trigger interrupt before insert on sync_runs begin select raise(abort,'synthetic interruption'); end"); err != nil {
				t.Fatal(err)
			}
			ctx := history.RequestBackfill(t.Context())
			if _, err = a.Sync(ctx); err == nil || !strings.Contains(err.Error(), "synthetic interruption") {
				t.Fatalf("expected interruption, got %v", err)
			}
			if _, err = db.Exec("drop trigger interrupt"); err != nil {
				t.Fatal(err)
			}
			out, err = a.Sync(ctx)
			if err != nil || calls != 4 || len(out.Artifacts) != 1 || !strings.Contains(out.Artifacts[0].NormalizedText, "synthetic unattributed") {
				t.Fatalf("resume: %v content calls=%d", err, calls)
			}

		})
	}
}
