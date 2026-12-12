# Rules

Every rule names what enforces it. A rule enforced only by prose is a gap to close. When the same mistake shows up a second time, it gets a check here and moves out of "Seen once".

## Enforced

| Rule | Enforced by | Past mistake it caught |
|---|---|---|
| `go.mod` and `go.sum` are tidy. | `make tidy-check` | none recorded |
| Go files are gofmt-formatted. | `make fmt` | none recorded |
| `go vet` is clean. | `make vet` | none recorded |
| `staticcheck` is clean. | `make staticcheck` | 2026-12-08: an unused SRT fidelity in `parse_test.go` (the test now asserts it) and an unused test field in `login_test.go`. |
| No function the binary cannot reach. | `make deadcode` (`deadcode ./...`, pinned) | 2026-12-08: 122 unreachable functions, most copied whole between the phase adapters (`sqlguard.go` was byte-identical in 11 packages). |
| No known vulnerability in code the binary reaches. | `make vulncheck` (`govulncheck`) | CI used Go 1.27.1 on 2026-12-08. On 2026-12-12, a local run with Go 1.27.5 passed after updating `x/net`, but CI still used Go 1.27.4. The `toolchain` directive in `go.mod` now selects Go 1.27.5. |
| No secret anywhere in git history. | `make secrets` (`gitleaks` over the full history; CI checks out with `fetch-depth: 0`) | none recorded |
| Tests pass, also under the race detector. | `make test`, `make test-race` | none recorded |
| Required docs exist. No tracked `.env`, database outside `testdata/`, OAuth token or client secret. No AWS, GitHub, Slack or private-key material in tracked files. | `scripts/hygiene.sh` (`make hygiene`) | none recorded |
| Sync never changes a source file. | `scripts/proof.sh` check 5 | none recorded |
| Sync against a read-only source directory succeeds, leaves no snapshot, and every path meetcrawl owns is 0700 or 0600. | `probe_promises.sh` in the verify skill, run by CI's "Source promises" step | 2026-12-08: it caught the 0755 config directory before the config fix. |
| `restricted` meetings stay out of MCP; every MCP call logs one `read_log` row. | `scripts/proof.sh` check 4, `scripts/proof_mcp.go`, `TestStdioMCPRefusedCallsAreLogged` | A refused call (empty query, a probed restricted id) left no row. |
| A privacy rule that sets `title_regex` makes `meetcrawl index` fail; it is never skipped. | `scripts/proof.sh` title_regex check | 2026-12-08: a `restricted` rule with `title_regex` was skipped in v0.1.0 and the meetings stayed visible to MCP as `private`. |
| A meeting whose artifacts are all `shareable` is indexed as `shareable`. | `scripts/proof.sh` shareable check | 2026-12-08: the merge started at `private`, so no meeting could ever be `shareable`. |
| `meetcrawl index` fails on an `[export_file] privacy_class` other than `private`. | `scripts/proof.sh` export_file privacy_class check | 2026-12-08: `restricted` there was ignored and the meetings stayed visible to MCP. |
| One OpenWhispr note is one meeting, and its segment times count from the start of the recording. | `TestOpenWhisprFieldsOfOneNoteAreOneMeeting` and `TestFormatTranscript` | 2026-12-08: epoch-millisecond times printed as `[498922000:33:20]` and one note became two meetings. Fixtures held only the other form. |
| The index rebuilds to the same rows. | `scripts/proof.sh` check 5 | none recorded |
| CLI reads leave a missing index absent. Search requires a completed index and keeps the result limit out of the query. | `scripts/proof.sh`, `index_reads_test.go` and `search_limit_test.go` in `internal/meet/cli` | `status` and `search` both created empty databases. `--limit=1` became part of the search text. |
| Unknown source schemas fail closed. | `scripts/proof.sh` check 7 | none recorded |
| No `crawlkit/remote` import; manifest is `crawlkit.control.v1`. | `scripts/proof.sh` check 6 | none recorded |
| The source snapshot is deleted after it is read. | `TestSyncLeavesNoCopyOfTheSourceDatabase` in `internal/whisp/sync` | #41: snapshot of the full OpenWhispr database stayed in the cache. |
| meetcrawl's own config directory is 0700 and `config.toml` is 0600, also when the directory already existed. A directory the user chose with `--config` keeps its mode. | `TestSaveKeepsOwnConfigDirPrivate` and `TestSaveLeavesUserChosenDirMode` in `internal/meetcrawl/config` | 2026-12-08: crawlkit's `WriteTOML` created the config directory as 0755 under `XDG_CONFIG_HOME`. The first fix then tightened any directory `--config` pointed at; K's review caught it. |
| A `v*` tag builds darwin and linux archives for amd64 and arm64 with the tag stamped into `meetcrawl --version`, ships them with `checksums.txt` (`shasum -a 256 -c` passes), and only from a commit on `main`. `go install` of a release tag reports that version; a commit install or a build from a checkout reports `0.0.0-dev`, so dev builds never change provenance hashes. | `TestResolveVersion`, `make release-check` (runs `scripts/release.sh`, which fails when the binary reports another version; `check.yml` runs it through `make check`) and the "Tag is on main" step of `.github/workflows/release.yml` | none recorded |
| Packaging preserves a populated output directory. Each archive contains one directory with the executable, README and license, without extended attributes. | `make release-output-check`, `make release-check` and `scripts/check_release.py` | The script removed existing output. macOS added AppleDouble files and extended attributes that caused warnings on Linux. |
| CI runs `make check` and `scripts/proof.sh` on every pull request and on `main`. | `.github/workflows/check.yml` | none recorded |
| A meeting without a transcript is skipped and counted, and a sync that finds none keeps the archive. | `internal/meet/cli/syncdetail_test.go`, `internal/*/api/missing_test.go`, `internal/granola/sync/sync_test.go` | 2026-12-08: one meeting without a transcript aborted the whole sync in eight adapters. |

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
