package recovery_test

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/recovery"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	ck "github.com/openclaw/crawlkit/backup"
)

func TestReadCoverageCountsAndComparesLocalEvidence(t *testing.T) {
	root := t.TempDir()
	c := config.Config{
		GmeetcrawlDB:  filepath.Join(root, "gemini #?.db"),
		WhispcrawlDB:  filepath.Join(root, "openwhispr.db"),
		ExportcrawlDB: filepath.Join(root, "legacy.db"),
		DBPath:        filepath.Join(root, "index.db"),
	}
	gmeet := coverageFixture(t, c.GmeetcrawlDB, `
create table artifacts(source_id text primary key, source_revision text, content_hash text, provenance_hash text);
insert into artifacts values
 ('synthetic-doc#notes', 'r1', 'c1', 'p1'),
 ('synthetic-doc#transcript', 'r1', 'c2', 'p2'),
 ('other#notes', 'r2', 'c3', 'p3');
create table originals(source_id text, source_revision text, content blob, content_hash text);
create table sync_runs(id integer primary key, code text, artifact_count integer, detail text);
insert into sync_runs values
 (1,'ok',2,'{"listed":3,"captured":2,"no_transcript":1,"private_field":"private diagnostic"}'),
 (2,'error',0,'private diagnostic');
`)
	if err := history.EnsureSchema(t.Context(), gmeet); err != nil {
		t.Fatal(err)
	}
	if _, err := gmeet.Exec(`insert into artifact_revisions(source_id,state_hash,fidelity,privacy_class,normalized_text,content_hash,provenance_hash,updated_at)
 values('synthetic-doc#notes','invalid','notes','private','synthetic','c1','p1','test')`); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{"first", "second"} {
		if _, err := gmeet.ExecContext(t.Context(), "insert into originals values ('synthetic-doc','r1',?,?)", []byte(payload), ck.SHA256Hex([]byte(payload))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gmeet.ExecContext(t.Context(), "insert into originals values ('other','r2',x'41','incorrect')"); err != nil {
		t.Fatal(err)
	}
	for path, values := range map[string]string{
		c.WhispcrawlDB:  "('1:summary', 'r1', 'c1', 'p1'), ('1:notes', 'r1','c2','p2')",
		c.ExportcrawlDB: "('a', 'r1','c1','p1')",
	} {
		db := coverageFixture(t, path, "create table artifacts(source_id text primary key, source_revision text, content_hash text, provenance_hash text); insert into artifacts values "+values)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	index := coverageFixture(t, c.DBPath, `
pragma journal_mode=wal;
create table meetings(meeting_id text primary key);
insert into meetings values ('m1'), ('m2');
create table meeting_contents(meeting_id text, content_hash text, primary key (meeting_id,content_hash));
insert into meeting_contents values ('m1','c1'),('m1','c2'),('m2','c4');
create table index_runs(id integer primary key);
insert into index_runs values (1);
create table content_sources(source text, source_id text, meeting_id text, source_revision text, content_hash text, provenance_hash text, primary key(source,source_id));
insert into content_sources values
 ('gmeet-gemini','synthetic-doc#notes','m1','r1','c1','p1'),
 ('gmeet-gemini','synthetic-doc#transcript','m1','r1','c2','old-provenance'),
 ('gmeet-gemini','no-longer-present','m2','r3','c4','p4'),
 ('openwhispr','1:summary','m1','r1','c1','p1'),
 ('grain','unavailable-archive','m2','r3','c4','p4');
`)
	for _, db := range []*sql.DB{gmeet, index} {
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}

	report, err := recovery.ReadCoverage(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	two, one := 2, 1
	if report.IndexState != "ready" || !reflect.DeepEqual(report.IndexedMeetings, &two) || len(report.Providers) != 17 {
		t.Fatalf("unexpected report header: %+v", report)
	}
	g := provider(t, report, "gmeet")
	wantLocal := &recovery.LocalCoverage{
		StateCheck: history.StateCheck{InvalidRevisions: 1},
		Records:    2, Artifacts: 3, Revisions: &one, LastSyncArtifacts: &two,
		Reconciliation: &recovery.SyncReconciliation{State: "unknown", Reason: "last successful sync predates capture identity tracking"},
		Originals:      &recovery.OriginalCoverage{Rows: 3, Invalid: 1, Missing: 1, Ambiguous: 2, VerifiedBytes: 11},
		LastSync:       &source.CaptureCounts{Listed: 3, Captured: 2, NoTranscript: 1},
	}
	wantIndex := &recovery.IndexCoverage{Meetings: 2, Links: 3, Matched: &one, Stale: &one, Unindexed: &one, Orphaned: &one}
	if g.ArchiveState != "ready" || !reflect.DeepEqual(g.Local, wantLocal) || !reflect.DeepEqual(g.Index, wantIndex) {
		t.Fatalf("unexpected Gemini row: %+v", g)
	}
	w := provider(t, report, "openwhispr")
	if w.Local == nil || w.Local.Records != 1 || w.Local.Artifacts != 2 || w.Index == nil || w.Index.Meetings != 1 {
		t.Fatalf("unexpected OpenWhispr row: %+v", w)
	}
	e := provider(t, report, "export-file")
	if e.ArchiveState != "legacy" || e.Local == nil || e.Local.Artifacts != 1 || e.Local.Originals != nil || e.Local.Revisions != nil || e.Local.LastSyncArtifacts != nil {
		t.Fatalf("unexpected legacy row: %+v", e)
	}
	missing := provider(t, report, "grain")
	if missing.ArchiveState != "missing" || missing.Local != nil || !reflect.DeepEqual(missing.Index, &recovery.IndexCoverage{Meetings: 1, Links: 1}) {
		t.Fatalf("unexpected missing row: %+v", missing)
	}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"synthetic-doc", "unavailable-archive", "private diagnostic", root} {
		if strings.Contains(string(payload), private) {
			t.Fatalf("unexpected private evidence in report: %q", private)
		}
	}
	after, err := os.ReadDir(root)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("report changed directory entries: before %v, after %v, error %v", before, after, err)
	}
}

func TestReadCoverageUnavailableStates(t *testing.T) {
	root := t.TempDir()
	c := config.Config{
		DBPath:        filepath.Join(root, "unbuilt.db"),
		GraincrawlDB:  filepath.Join(root, "busy.db"),
		FathomcrawlDB: filepath.Join(root, "invalid.db"),
	}
	index := coverageFixture(t, c.DBPath, "create table index_runs(id integer primary key)")
	if err := index.Close(); err != nil {
		t.Fatal(err)
	}
	coverageFixture(t, c.GraincrawlDB, "pragma journal_mode=wal; create table artifacts(source_id text)")
	if err := os.WriteFile(c.FathomcrawlDB, []byte("not SQLite"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := recovery.ReadCoverage(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if report.IndexState != "unbuilt" || report.IndexedMeetings != nil {
		t.Fatalf("unexpected index summary: %+v", report)
	}
	for source, state := range map[string]string{"grain": "busy", "fathom": "unreadable", "export-file": "missing"} {
		row := provider(t, report, source)
		if row.ArchiveState != state || row.Local != nil || row.Index != nil {
			t.Errorf("unexpected unavailable provider: %+v", row)
		}
	}
}

func coverageFixture(t *testing.T, path, ddl string) *sql.DB {
	t.Helper()
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(t.Context(), ddl); err != nil {
		t.Fatal(err)
	}
	return db
}

func provider(t *testing.T, report recovery.Coverage, name string) recovery.ProviderCoverage {
	t.Helper()
	for _, row := range report.Providers {
		if row.Source == name {
			return row
		}
	}
	t.Fatalf("missing provider %s", name)
	return recovery.ProviderCoverage{}
}
