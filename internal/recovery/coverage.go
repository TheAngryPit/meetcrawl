package recovery

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	ck "github.com/openclaw/crawlkit/backup"
)

type Coverage struct {
	IndexState      string             `json:"index_state"`
	IndexedMeetings *int               `json:"indexed_meetings"`
	Providers       []ProviderCoverage `json:"providers"`
}

type FileScan struct {
	State  string `json:"state"`
	Scope  string `json:"scope,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func fileScan(scope string, row ProviderCoverage) FileScan {
	if scope == "" {
		return FileScan{State: "unsupported", Reason: "adapter does not capture files directly"}
	}
	if row.Local == nil {
		return FileScan{State: "unknown", Scope: scope, Reason: "archive " + row.ArchiveState}
	}
	files := row.Local.Files
	if files == nil || files.LastSync == nil {
		return FileScan{State: "not_scanned", Scope: scope, Reason: "no recorded file scan"}
	}
	if files.LastSync.Scope != "" {
		scope = files.LastSync.Scope
	}
	if files.Invalid > 0 {
		return FileScan{State: "invalid", Scope: scope, Reason: "stored files failed verification"}
	}
	scan := FileScan{Scope: scope, State: files.LastSync.State}
	switch {
	case files.LastSync.ListingFailed:
		scan.Reason = "listing incomplete"
	case scan.State == "unfinished":
		scan.Reason = "scan did not finish"
	case scan.State == "failed":
		scan.Reason = "scan failed or captured no files"
	case scan.State == "partial":
		scan.Reason = "some files unavailable"
	}
	return scan
}

type ProviderCoverage struct {
	FileScan     FileScan       `json:"file_scan"`
	Source       string         `json:"source"`
	ArchiveState string         `json:"archive_state"`
	Local        *LocalCoverage `json:"local"`
	Index        *IndexCoverage `json:"index"`
}

type SyncReconciliation struct {
	State             string `json:"state"`
	ObservedArtifacts int    `json:"observed_artifacts"`
	ObservedRecords   int    `json:"observed_records"`
	RetainedRecords   int    `json:"retained_records"`
	Reason            string `json:"reason,omitempty"`
}

type LocalCoverage struct {
	history.StateCheck
	Inventory          *history.Inventory    `json:"inventory"`
	PendingTranscripts int                   `json:"pending_transcripts"`
	Reconciliation     *SyncReconciliation   `json:"reconciliation,omitempty"`
	Files              *material.Coverage    `json:"files"`
	Records            int                   `json:"records"`
	Artifacts          int                   `json:"artifacts"`
	Revisions          *int                  `json:"revisions"`
	Originals          *OriginalCoverage     `json:"originals"`
	LastSyncArtifacts  *int                  `json:"last_sync_artifacts"`
	LastSync           *source.CaptureCounts `json:"last_sync"`
}

type OriginalCoverage struct {
	Rows          int   `json:"rows"`
	Invalid       int   `json:"invalid"`
	Missing       int   `json:"missing"`
	Ambiguous     int   `json:"ambiguous"`
	VerifiedBytes int64 `json:"verified_bytes"`
}

type IndexCoverage struct {
	Meetings  int  `json:"meetings"`
	Links     int  `json:"links"`
	Matched   *int `json:"matched"`
	Stale     *int `json:"stale"`
	Unindexed *int `json:"unindexed"`
	Orphaned  *int `json:"orphaned"`
}

const (
	coverageReady      = "ready"
	coverageMissing    = "missing"
	coverageLegacy     = "legacy"
	coverageBusy       = "busy"
	coverageUnreadable = "unreadable"
	coverageUnbuilt    = "unbuilt"
)

type artifactFingerprint struct {
	revision   string
	content    string
	provenance string
}

type coverageLink struct {
	meeting string
	artifactFingerprint
}

// ReadCoverage reports local archives and their index links from quiescent databases.
func ReadCoverage(ctx context.Context, c config.Config) (Coverage, error) {
	var report Coverage
	var indexRows map[source.Kind]map[string]coverageLink
	report.IndexState = inspectCoverageDatabase(c.DBPath, func(db *sql.DB) (string, error) {
		var state string
		var err error
		state, report.IndexedMeetings, indexRows, err = readCoverageIndex(ctx, db)
		return state, err
	})
	if report.IndexState != coverageReady {
		report.IndexedMeetings, indexRows = nil, nil
	}

	for _, name := range registry.Names() {
		if err := ctx.Err(); err != nil {
			return Coverage{}, err
		}
		entry, _ := registry.EntryFor(name)
		row := ProviderCoverage{Source: name.String()}
		var artifacts map[string]artifactFingerprint
		row.ArchiveState = inspectCoverageDatabase(entry.ArchivePath(config.ConfigView(c)), func(db *sql.DB) (string, error) {
			var state string
			var err error
			state, row.Local, artifacts, err = readCoverageArchive(ctx, db, entry.Kind)
			return state, err
		})
		if row.ArchiveState != coverageReady && row.ArchiveState != coverageLegacy {
			row.Local, artifacts = nil, nil
		}
		if indexRows != nil {
			row.Index = compareCoverageIndex(indexRows[entry.Kind], artifacts)
		}
		row.FileScan = fileScan(entry.FileScope, row)
		report.Providers = append(report.Providers, row)
	}
	return report, ctx.Err()
}

// An immutable SQLite connection cannot create WAL or SHM files. Check for
// journal data and observable database changes before trusting the result.
func inspectCoverageDatabase(path string, read func(*sql.DB) (string, error)) string {
	if path == "" {
		return coverageMissing
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return coverageUnreadable
	}
	real, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, os.ErrNotExist) {
		return coverageMissing
	}
	if err != nil {
		return coverageUnreadable
	}
	begin, err := os.Stat(real)
	if err != nil || !begin.Mode().IsRegular() {
		return coverageUnreadable
	}
	if state := coverageJournalState(real); state != coverageReady {
		return state
	}

	uriPath := filepath.ToSlash(real)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath, RawQuery: "mode=ro&immutable=1&_pragma=trusted_schema(0)&_pragma=query_only(1)&_pragma=temp_store(MEMORY)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return coverageUnreadable
	}
	state, readErr := read(db)
	closeErr := db.Close()

	end, err := os.Stat(abs)
	if errors.Is(err, os.ErrNotExist) || err == nil && (!os.SameFile(begin, end) || begin.Size() != end.Size() || !begin.ModTime().Equal(end.ModTime())) {
		return coverageBusy
	}
	if err != nil {
		return coverageUnreadable
	}
	if journalState := coverageJournalState(real); journalState != coverageReady {
		return journalState
	}
	if readErr != nil || closeErr != nil {
		return coverageUnreadable
	}
	return state
}

func coverageJournalState(path string) string {
	for _, suffix := range []string{"-wal", "-journal"} {
		info, err := os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return coverageUnreadable
		}
		if info.Size() != 0 {
			return coverageBusy
		}
	}
	return coverageReady
}

func coverageTables(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, "select name from sqlite_schema where type='table'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables[name] = true
	}
	return tables, rows.Err()
}

func readCoverageArchive(ctx context.Context, db *sql.DB, kind source.Kind) (string, *LocalCoverage, map[string]artifactFingerprint, error) {
	tables, err := coverageTables(ctx, db)
	if err != nil || !tables["artifacts"] {
		return coverageUnreadable, nil, nil, err
	}
	artifacts, err := coverageArtifacts(ctx, db)
	if err != nil {
		return coverageUnreadable, nil, nil, err
	}
	records := make(map[string]bool)
	for id := range artifacts {
		records[recordID(kind, id)] = true
	}
	counts := &LocalCoverage{Records: len(records), Artifacts: len(artifacts)}
	counts.StateCheck, err = history.InspectState(ctx, db)
	if err != nil {
		return coverageUnreadable, nil, nil, err
	}
	counts.Inventory, err = history.InspectInventory(ctx, db)
	if err != nil {
		return coverageUnreadable, nil, nil, err
	}
	state := coverageReady
	if tables["artifact_revisions"] {
		var count int
		if err := db.QueryRowContext(ctx, "select count(*) from artifact_revisions").Scan(&count); err != nil {
			return coverageUnreadable, nil, nil, err
		}
		counts.Revisions = &count
	} else {
		state = coverageLegacy
	}
	if tables["pending_transcripts"] {
		if err := db.QueryRowContext(ctx, "select count(*) from pending_transcripts").Scan(&counts.PendingTranscripts); err != nil {
			return coverageUnreadable, nil, nil, err
		}
	}
	if tables["originals"] {
		counts.Originals, err = coverageOriginals(ctx, db, kind, artifacts)
		if err != nil {
			return coverageUnreadable, nil, nil, err
		}
	} else {
		state = coverageLegacy
	}
	if tables["sync_runs"] {
		var count, runID int
		var detail string
		err := db.QueryRowContext(ctx, "select id,artifact_count,coalesce(detail,'') from sync_runs where code=? order by id desc limit 1", source.OutcomeOK).Scan(&runID, &count, &detail)
		if err == nil {
			counts.LastSyncArtifacts = &count
			counts.LastSync = source.ParseCaptureCounts(detail)
			counts.Reconciliation = &SyncReconciliation{State: "unknown", Reason: "last successful sync predates capture identity tracking"}
			if tables["last_capture_ids"] {
				counts.Reconciliation, err = reconcileCapture(ctx, db, kind, runID, count, counts.LastSync, len(records))
				if err != nil {
					return coverageUnreadable, nil, nil, err
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return coverageUnreadable, nil, nil, err
		}
	} else {
		state = coverageLegacy
	}
	counts.Files, err = material.Inspect(ctx, db)
	if err != nil {
		return coverageUnreadable, nil, nil, err
	}
	return state, counts, artifacts, nil
}

func coverageArtifacts(ctx context.Context, db *sql.DB) (map[string]artifactFingerprint, error) {
	rows, err := db.QueryContext(ctx, "select source_id, source_revision, content_hash, provenance_hash from artifacts")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	artifacts := make(map[string]artifactFingerprint)
	for rows.Next() {
		var id string
		var fingerprint artifactFingerprint
		if err := rows.Scan(&id, &fingerprint.revision, &fingerprint.content, &fingerprint.provenance); err != nil {
			return nil, err
		}
		artifacts[id] = fingerprint
	}
	return artifacts, rows.Err()
}

func recordID(kind source.Kind, id string) string {
	if kind == source.KindOpenWhispr {
		base, _, _ := strings.Cut(id, ":")
		return base
	}
	return originalCoverageID(kind, id)
}

func reconcileCapture(ctx context.Context, db *sql.DB, kind source.Kind, runID, count int, counts *source.CaptureCounts, total int) (*SyncReconciliation, error) {
	unknown := &SyncReconciliation{State: "unknown", Reason: "captured identities do not match the recorded sync or archive"}
	if counts == nil {
		return unknown, nil
	}
	rows, err := db.QueryContext(ctx, `select c.run_id,c.source_id,a.source_id is not null
from last_capture_ids c left join artifacts a using(source_id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	observed := map[string]bool{}
	n := 0
	for rows.Next() {
		var run int
		var id string
		var present bool
		if err := rows.Scan(&run, &id, &present); err != nil {
			return nil, err
		}
		if run != runID || !present {
			return unknown, nil
		}
		observed[recordID(kind, id)] = true
		n++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if n != count || len(observed) != counts.Captured {
		return unknown, nil
	}
	return &SyncReconciliation{State: "complete", ObservedArtifacts: n, ObservedRecords: len(observed), RetainedRecords: total - len(observed)}, nil
}

func originalCoverageID(kind source.Kind, id string) string {
	if kind == source.KindGMeetGemini {
		if doc, ok := strings.CutSuffix(id, "#notes"); ok {
			return doc
		}
		return strings.TrimSuffix(id, "#transcript")
	}
	return id
}

func coverageOriginals(ctx context.Context, db *sql.DB, kind source.Kind, artifacts map[string]artifactFingerprint) (*OriginalCoverage, error) {
	type key struct{ id, revision string }
	candidates := make(map[key]int)
	for id, fingerprint := range artifacts {
		candidates[key{originalCoverageID(kind, id), fingerprint.revision}] = 0
	}

	rows, err := db.QueryContext(ctx, "select source_id, source_revision, content, content_hash, typeof(content) from originals")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var report OriginalCoverage
	for rows.Next() {
		var match key
		var data sql.RawBytes
		var digest, storage string
		if err := rows.Scan(&match.id, &match.revision, &data, &digest, &storage); err != nil {
			return nil, err
		}
		report.Rows++
		if storage != "blob" || len(data) == 0 || ck.SHA256Hex(data) != digest {
			report.Invalid++
			continue
		}
		report.VerifiedBytes += int64(len(data))
		if _, ok := candidates[match]; ok {
			candidates[match]++
		}
	}
	for id, fingerprint := range artifacts {
		switch candidates[key{originalCoverageID(kind, id), fingerprint.revision}] {
		case 0:
			report.Missing++
		case 1:
		default:
			report.Ambiguous++
		}
	}
	return &report, rows.Err()
}

func readCoverageIndex(ctx context.Context, db *sql.DB) (string, *int, map[source.Kind]map[string]coverageLink, error) {
	tables, err := coverageTables(ctx, db)
	if err != nil {
		return coverageUnreadable, nil, nil, err
	}
	if !tables["index_runs"] {
		if tables["meetings"] || tables["content_sources"] {
			return coverageLegacy, nil, nil, nil
		}
		return coverageUnbuilt, nil, nil, nil
	}
	var built bool
	if err := db.QueryRowContext(ctx, "select exists(select 1 from index_runs)").Scan(&built); err != nil {
		return coverageUnreadable, nil, nil, err
	}
	if !built {
		return coverageUnbuilt, nil, nil, nil
	}
	if !tables["meetings"] || !tables["content_sources"] || !tables["meeting_contents"] {
		return coverageLegacy, nil, nil, nil
	}
	var meetings int
	if err := db.QueryRowContext(ctx, "select count(*) from meetings").Scan(&meetings); err != nil {
		return coverageUnreadable, nil, nil, err
	}

	rows, err := db.QueryContext(ctx, `
select s.source, s.source_id, s.meeting_id, s.source_revision, s.content_hash, s.provenance_hash
from content_sources s
join meetings m on m.meeting_id = s.meeting_id
join meeting_contents c on c.meeting_id = s.meeting_id and c.content_hash = s.content_hash`)
	if err != nil {
		return coverageUnreadable, nil, nil, err
	}
	defer rows.Close()
	links := make(map[source.Kind]map[string]coverageLink)
	for rows.Next() {
		var kind source.Kind
		var id string
		var link coverageLink
		if err := rows.Scan(&kind, &id, &link.meeting, &link.revision, &link.content, &link.provenance); err != nil {
			return coverageUnreadable, nil, nil, err
		}
		if links[kind] == nil {
			links[kind] = make(map[string]coverageLink)
		}
		links[kind][id] = link
	}
	return coverageReady, &meetings, links, rows.Err()
}

func compareCoverageIndex(links map[string]coverageLink, artifacts map[string]artifactFingerprint) *IndexCoverage {
	meetings := make(map[string]bool)
	matched, stale, orphaned := 0, 0, 0
	for id, link := range links {
		meetings[link.meeting] = true
		if fingerprint, ok := artifacts[id]; !ok {
			orphaned++
		} else if fingerprint == link.artifactFingerprint {
			matched++
		} else {
			stale++
		}
	}
	counts := &IndexCoverage{Meetings: len(meetings), Links: len(links)}
	if artifacts != nil {
		unindexed := len(artifacts) - matched - stale
		counts.Matched, counts.Stale = &matched, &stale
		counts.Unindexed, counts.Orphaned = &unindexed, &orphaned
	}
	return counts
}
