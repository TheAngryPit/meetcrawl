---
name: verify-meetcrawl
description: Verify meetcrawl by driving the built `meetcrawl` binary against synthetic fixtures in a temporary HOME. Proves the ISA criteria (no source writes, no snapshot left behind, private file modes) and runs the headless proof from docs/SPEC.md section 9. Use before claiming any meetcrawl change works, and when reviewing a pull request.
---

# verify-meetcrawl

meetcrawl is a CLI plus a stdio MCP server. A user runs `meetcrawl init`, `sync`, `index`, `search` and `mcp`. This skill drives those commands on synthetic fixtures with a throwaway `HOME`, so it never touches a real archive.

Done for a product change means both of these exit 0 on a clean checkout with no network credentials:

```bash
make check && scripts/proof.sh
export RUN_ID="$(date -u +%Y%m%dT%H%M%SZ)"
.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify doctor
.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify drive --feature source-promises
```

## Launch

There is no server. Each drive builds the binary into a scratch directory and runs every command with its own `HOME`.

```bash
export REPO_ROOT="$(git rev-parse --show-toplevel)"
export RUN_ID="${RUN_ID:-$(date -u +%Y%m%dT%H%M%SZ)-$$}"
export EVIDENCE_DIR="${EVIDENCE_DIR:-/tmp/meetcrawl-verify-evidence/$RUN_ID}"
cd "$REPO_ROOT"
```

## Doctor

```bash
.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify doctor
```

It checks that `REPO_ROOT` is the git top level, that `go`, `sqlite3`, `sha256sum` and `make` are on `PATH`, and records the hash of [docs/SPEC.md](../../../docs/SPEC.md). Fix anything it reports before driving.

## Drive

Read [features/README.md](features/README.md), pick a feature and run:

```bash
.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify drive --feature <feature-id>
```

Feature IDs are the file names in `features/` without `.md`. For a code change, drive `source-promises` and `phase1-headless-proof`, plus `privacy-rules` when it touches config, indexing or MCP. A drive fails if [docs/SPEC.md](../../../docs/SPEC.md) changed during the run.

## Evidence

Everything goes to `$EVIDENCE_DIR`, outside the repo and outside the gitignored `proof/`:

- `doctor.log`, `drive-<feature-id>.log` and `spec.sha256`.
- `summary.txt`, one line per drive with the feature ID and exit code.

Drive the commands a user runs. Do not call internal Go functions or test helpers to prove a feature. Check what changed on disk (files, modes, rows), not only the command output.

## Cleanup

```bash
.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify cleanup
test -f "$EVIDENCE_DIR/summary.txt"
```

Cleanup removes `/tmp/meetcrawl-verify-scratch/$RUN_ID`, which holds the built binary, the fixture copies and the temporary homes. It never removes `$EVIDENCE_DIR`. No process outlives a drive.

## Helpers

- `bin/meetcrawl-verify {doctor|drive --feature <id>|cleanup}`: the driver.
- `bin/probe_promises.sh <scratch-dir>`: builds the binary and checks ISC-1, ISC-2 and ISC-5. `drive --feature source-promises` runs it.
- `bin/probe_privacy.sh <scratch-dir>`: drives the privacy rules through `index` and `mcp`. `drive --feature privacy-rules` runs it.
- `bin/test_drive_pipeline.sh`: proves a failing `make check` fails the drive. `make check` runs it.
