# Rules

Every rule names what enforces it. A rule enforced only by prose is a gap to close. When the same mistake shows up a second time, it gets a check here and moves out of "Seen once".

## Enforced

| Rule | Enforced by | Past mistake it caught |
|---|---|---|
| Populate every registered source in one backup. Restore and export every original, then verify the restricted MCP list. | `check_all_sources` in `scripts/check_recovery.py` | A registered source counted toward coverage with an empty archive. |
| Incomplete Granola MCP scans must leave prior captures intact. Preserve stale batches and never recreate manually removed recovery files after a quota retry. Distinguish setup and quota failures from warnings after commit. Restore both revisions and keep restricted records out of MCP. | `scripts/check_granola_mcp.py` via `scripts/proof.sh` | Synthetic interrupted capture and offline recovery. |
| Local meeting imports require an explicit folder. Preserve searchable content and original bytes through restore and reject partial connector pages. | `scripts/check_recovery.py`, `scripts/check_schedule.py` and `contrib/chatgpt-meetings/test_export.py` | Synthetic restore and pagination checks. |
| A malformed fixture option must never select live sync. Reject linked fixture audio and colliding archive paths. | `check_provider_boundaries` in `scripts/check_recovery.py` | Synthetic review reproduced all three cases. |
| A timing-only edit survives recovery even when the normalized text and provider revision stay unchanged. A retry adds no duplicate. | `check_segment_edits` and `check_all_sources` in `scripts/check_recovery.py` | Grain segment boundaries were lost during normalization. |
| Verify content hashes and indexed source records before publishing or restoring a snapshot. | `check_inconsistent_sources` in `scripts/check_recovery.py` | Valid SQLite and encrypted chunks hid a damaged original and a different archive of the same kind. |
| File-only imports retain revisions and verify every object before backup, restore or private export. | `check_file_capture` in `scripts/check_recovery.py`, `TestRejectDamagedObjects` | A database integrity check alone accepted a modified recording chunk. |
| A partial sync retains missing items. Restoring a verified encrypted snapshot preserves current data, revisions and originals. Corruption and existing destinations stop recovery. | `scripts/check_recovery.py` in `scripts/proof.sh`, `TestCommittedWALAndMultipleChunks` | A later export omitted a file and erased its only archived copy. |
| Last capture membership survives unchanged syncs and restore. Missing evidence stays unknown. Drive reuses only verified content and tl;dv reconciles date windows. | `scripts/check_reconciliation.py`, `scripts/check_drive_files.py` and `scripts/check_tldv_files.py` via `scripts/proof.sh` | Unchanged records kept old timestamps. |
| Krisp meeting folders keep distinct names across sessions. Granola private notes require explicit consent. | `scripts/check_note_exports.py` | Flat scans skipped the meeting subdirectories created by Krisp. |
| A failed scheduled capture leaves the remaining sources and backup eligible. All five sources must restore the exact captured bytes. | `scripts/check_schedule.py`, `scripts/check_recovery.py` | Local folder availability is independent of the backup deadline. |
| Replication never copies the key or stray files. An idle check retries pending snapshots without overwriting existing copies. | `scripts/check_schedule.py`, `TestReplicateResumesAndProtectsSnapshots` | A successful local backup can outlive a disconnected volume. |
| Backups require key and source continuity. The periodic command detects changes and deadlines independently, retries failures and never prunes snapshots. | `scripts/check_backup_continuity.py` via `scripts/proof.sh` | A changed key or missing archive could silently split a backup history. |
| Drive recording sync preserves verified MP4 revisions across restore. Incomplete listings and changed downloads fail visibly. | `scripts/check_drive_files.py` via `scripts/proof.sh` | One inaccessible folder prevented capture from a readable sibling. |
| Check stored transcript state before backup, export and replacement. | `scripts/check_state_integrity.py` via `scripts/proof.sh` | Text checks missed changes to privacy, calendar links, timestamps and provenance. |
| Transcript identities, original payloads and revision references must survive narrower scans. | `scripts/check_transcript_inventory.py` via `scripts/proof.sh` | Row hashes missed deleted originals, revisions and retained records. |
| Check file metadata separately for each capture, including those sharing identical bytes. | `scripts/check_recovery.py` and `TestMetadataReceiptsUpgradeOnRecapture` | Valid bytes masked changes to the name, kind, MIME type or capture date. |
| Completed file receipts must resolve to preserved captures during backup and restore. | `scripts/check_recovery.py` and material tests | Deleting objects and their metadata together hid missing recordings. |
| Grain downloads never forward API credentials to media hosts. Repeated cursors or missing lists fail without losing completed downloads. | `scripts/check_grain_files.py` via `scripts/proof.sh` | Missing lists looked like empty results. |
| Fireflies, Circleback and tl;dv capture media without storing temporary URLs or forwarding credentials. Incomplete listings fail visibly. | `scripts/check_fireflies_files.py`, `scripts/check_circleback_files.py` and `scripts/check_tldv_files.py` via `scripts/proof.sh` | none recorded |
| Only a Gemini document ID can match a Calendar Drive attachment. A reused Meet link needs time overlap. | `scripts/check_calendar_scope.py` and `TestReusableMeetLinkDoesNotMatchOutsideEvent` | An unrelated attachment with the same ID moved a Grain meeting to the wrong date. |
| `go.mod` and `go.sum` are tidy. | `make tidy-check` | none recorded |
| Go files are gofmt-formatted. | `make fmt` | none recorded |
| `go vet` is clean. | `make vet` | none recorded |
| `staticcheck` is clean. | `make staticcheck` | 2026-12-08: an unused SRT fidelity in `parse_test.go` (the test now asserts it) and an unused test field in `login_test.go`. |
| No function the binary cannot reach. | `make deadcode` (`deadcode ./...`, pinned) | 2026-12-08: 122 unreachable functions, most copied whole between the phase adapters (`sqlguard.go` was byte-identical in 11 packages). |
| No known vulnerability in code the binary reaches. | `make vulncheck` (`govulncheck`) | CI failed with Go 1.27.1 on 2026-12-08 and 1.27.4 on 2026-12-12. CI and release builds both read the `toolchain` line in `go.mod`. A newer local Go can hide an outdated pin. |
| No secret anywhere in git history. | `make secrets` (`gitleaks` over the full history; CI checks out with `fetch-depth: 0`) | none recorded |
| Tests pass, also under the race detector. | `make test`, `make test-race` | none recorded |
| Required docs exist. No tracked `.env`, database outside `testdata/`, OAuth token or client secret. No AWS, GitHub, Slack or private-key material in tracked files. | `scripts/hygiene.sh` (`make hygiene`) | none recorded |
| Sync never changes a source file. | `scripts/proof.sh` check 5 | none recorded |
| Sync against a read-only source directory succeeds, leaves no snapshot, and every path meetcrawl owns is 0700 or 0600. | `probe_promises.sh` in the verify skill, run by CI's "Source promises" step | 2026-12-08: it caught the 0755 config directory before the config fix. |
| MCP hides restricted meetings unless allowed. Every tool call logs one row and every text result has the untrusted prefix. | `scripts/proof.sh` check 4, `scripts/proof_mcp.go`, `TestStdioMCPRefusedCallsAreLogged` | Refused calls and invalid arguments could skip logging or return unmarked errors. |
| MCP tool results fit 256 KiB after encoding. | `TestStdioMCPMeetingResponseSize` | The full structured copy survived text truncation. |
| CLI reads leave the index untouched. Only a completed index can answer a search. | `TestStatusOnFreshHomeDoesNotCreateIndex`, `TestSearchRequiresCompletedIndex`, `scripts/proof.sh` | An older status command created an empty database. Searching it looked like a successful query with no matches. |
| Search accepts a positive limit in either form and logs successful queries by hash. | `TestOwnerSearchParsesLimitEqualsAndLogsOnlyQueryHash` | The joined flag became query text. Invalid limits silently used the default and generated extra audit rows. |
| Every privacy rule has a known class and any named source must be registered. | `scripts/proof.sh` unknown-class and unknown-kind checks | Rules with typos passed when no row matched. |
| A privacy rule that sets `title_regex` makes `meetcrawl index` fail; it is never skipped. | `scripts/proof.sh` title_regex check | 2026-12-08: a `restricted` rule with `title_regex` was skipped in v0.1.0 and the meetings stayed visible to MCP as `private`. |
| A meeting whose artifacts are all `shareable` is indexed as `shareable`. | `scripts/proof.sh` shareable check | 2026-12-08: the merge started at `private`, so no meeting could ever be `shareable`. |
| `meetcrawl index` fails on an `[export_file] privacy_class` other than `private`. | `scripts/proof.sh` export_file privacy_class check | 2026-12-08: `restricted` there was ignored and the meetings stayed visible to MCP. |
| One OpenWhispr note is one meeting, and its segment times count from the start of the recording. | `TestOpenWhisprFieldsOfOneNoteAreOneMeeting` and `TestFormatTranscript` | 2026-12-08: epoch-millisecond times printed as `[498922000:33:20]` and one note became two meetings. Fixtures held only the other form. |
| A recurring meeting with a known original start keeps its ID on reschedule. A changed restricted recording requires a new grant. | `scripts/check_rescheduled.py` via `scripts/proof.sh` | Moving one occurrence to a new date changed its ID. Check offline recovery and all three MCP reads. |
| The index rebuilds to the same rows and keeps separate occurrences of a recurring event. | `scripts/proof.sh` check 5, `TestRecurringEventSignalsSelectOccurrence`, `TestCalendarHintsKeepRecurringOccurrencesSeparate` | A partial calendar assigned another week to the only visible date. The packaged `probe_privacy.sh` weekly check covers this case. |
| Overlapping recordings with a shared UID and no Calendar match form one meeting with the strictest class. Scheduled starts remain distinct. | `TestMatchedOverlappingScheduledOccurrencesRemainSeparate`, `probe_privacy.sh` offset check on the packaged binary | A one-minute difference between two recordings split the event and its privacy rules. |
| Both tabs in a Gemini document map to one meeting, including plain-text exports. | `TestSyncGeminiExportFormats`, `TestGeminiDocumentTabsShareNotesMeetingID` | Markdown export errors prevented the plain-text fallback. Without Calendar the two tabs became two meetings. |
| A failed Google keychain update must not report a successful file login shadowed by a readable token. Reject competing stores on load. | `TestTokenStoreRejectsFallbackWhenOldKeychainTokenRemains`, `TestTokenStoreRefusesAmbiguousLoginAfterKeychainRecovers` | A later sync could use the previous account. |
| Calendar inherits Meet paths unless overridden and accepts a keychain-only login. | `TestCalendarInheritsGMeetPathsUnlessOverridden`, `TestListEventsWithOnlyKeychain` | Duplicate defaults and a file check skipped configured logins. |
| Unknown source schemas fail closed. | `scripts/proof.sh` check 7 | none recorded |
| No `crawlkit/remote` import; manifest is `crawlkit.control.v1`. | `scripts/proof.sh` check 6 | none recorded |
| The source snapshot is deleted after it is read. | `TestSyncLeavesNoCopyOfTheSourceDatabase` in `internal/whisp/sync` | #41: snapshot of the full OpenWhispr database stayed in the cache. |
| meetcrawl's own config directory is 0700 and `config.toml` is 0600, also when the directory already existed. A directory the user chose with `--config` keeps its mode. | `TestSaveKeepsOwnConfigDirPrivate` and `TestSaveLeavesUserChosenDirMode` in `internal/meetcrawl/config` | 2026-12-08: crawlkit's `WriteTOML` created the config directory as 0755 under `XDG_CONFIG_HOME`. The first fix then tightened any directory `--config` pointed at; K's review caught it. |
| A `v*` tag builds darwin and linux archives for amd64 and arm64 with the tag stamped into `meetcrawl --version`, ships them with `checksums.txt` (`shasum -a 256 -c` passes), and only from a commit on `main`. `go install` of a release tag reports that version; a commit install or a build from a checkout reports `0.0.0-dev`, so dev builds never change provenance hashes. | `TestResolveVersion`, `make release-check` (runs `scripts/release.sh`, which fails when the binary reports another version; `check.yml` runs it through `make check`) and the "Tag is on main" step of `.github/workflows/release.yml` | none recorded |
| CI runs `make check` and `scripts/proof.sh` on every pull request and on `main`. | `.github/workflows/check.yml` | none recorded |
| The proof and source probes ignore the caller's `MEETCRAWL_CONFIG`. | `meetcrawl-verify` drives for headless proof and source promises | Both probes tried to initialize the caller's config despite setting a temporary home. |
| Packaging requires a fresh or empty output directory. It refuses a symbolic link as the destination. | `make release-check` | The release script tried to remove the directory before building. It also wrote packages through a link into a different directory. |
| Each archive contains only the executable, README and license in its versioned folder. | `scripts/check_release.py` during `make release-check` | Mac builds included workstation owner names and extended attributes. |
| The owner can compare local captures to the index without writing to either. Last successful listing counts survive recovery. | `check_all_sources` in `scripts/check_recovery.py`, `TestSyncSkipsAMeetingWithoutATranscript` | Eight providers printed skipped transcript counts but lost them on exit. |
| A meeting without a transcript is skipped and counted, and a sync that finds none keeps the archive. | `internal/meet/cli/syncdetail_test.go`, `internal/*/api/missing_test.go`, `internal/granola/sync/sync_test.go` | 2026-12-08: one meeting without a transcript aborted the whole sync in eight adapters. |
| Transcript scans reject missing lists and repeated identities. Provider errors must omit secrets and cursors. | API pagination tests and `scripts/check_pagination.py` via `scripts/proof.sh` | Missing later pages yielded partial success. |
| Granola notes and transcripts need a complete page sequence. Errors omit cursors and preserve the last successful archive. | `scripts/check_granola_pages.py` via `scripts/proof.sh` | Missing cursors silently truncated both lists. |

## Prose only (gaps)

| Rule | Why it is still prose |
|---|---|
| Fixtures are synthetic: no real name, meeting or personal data. | No automatic check can tell a real name from a synthetic one. Reviewers check new files under `testdata/`. |
| GitHub Actions are pinned by commit SHA. | No check yet. All current actions are pinned. |

## Seen once

A failure seen once is written here. The second time it gets a check.

- 2026-12-08: an empty file named `undefined` was committed with the launch docs and passed `make check`.

## Exceptions

None. An exception needs a reason, an expiry date and the owner's approval, and it is listed here.
