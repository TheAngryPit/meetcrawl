# Headless proof (SPEC section 9)

`make check && scripts/proof.sh` on a clean checkout with no network credentials. It covers the seven checks in docs/SPEC.md section 9.

## Sub-features

- `proof-sync-ingest`: `meetcrawl sync` ingests the expected artifact counts for every registered source fixture.
- `proof-index-dedup`: index meetings, calendar dedup, `adhoc:` meetings, pt-PT search without accents.
- `proof-mcp-readlog`: MCP over stdio, the untrusted prefix, `restricted` hidden, four `read_log` rows for the four calls the proof makes.
- `proof-readonly-rebuild`: source sha256 unchanged, index rebuild gives the same row hash.
- `proof-metadata-deps`: `meetcrawl metadata --json` is `crawlkit.control.v1`, no `crawlkit/remote` import.
- `proof-unsupported-schema`: an unknown schema exits non-zero with `unsupported_schema`.
- `proof-commands`: After `init`, check `doctor`, zero status counts and the JSON error for a first search. Neither read creates an index. Also check `auth` without OAuth, `status` after indexing, `--limit=1` on a Portuguese search and the registry synthetic test.
- `proof-privacy`: refuse `title_regex`, unknown source kinds, unknown classes and unsupported `[export_file] privacy_class` settings. A `shareable` rule yields `shareable` meetings.

## How to get to it (user POV)

- From the repo root, with fixtures only and no live credentials.

## Driving it with meetcrawl-verify

- Run `meetcrawl-verify doctor`, then `.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify drive --feature phase1-headless-proof` with the same `RUN_ID`.
- Pass: exit 0 and `drive-<feature-id>.log` ends with `[proof] proof ok` and `drive ok feature=phase1-headless-proof`.
- `scripts/proof.sh` also writes `proof/summary.json` and `proof/*.log`, which are gitignored. Quote `$EVIDENCE_DIR/drive-<feature-id>.log` in a pull request, not `proof/`.

## Gotchas

- A failing `make check` stops the drive before `scripts/proof.sh` runs. `bin/test_drive_pipeline.sh` proves that.
- The drive sets `MEETCRAWL_CONFIG=/dev/null` for the proof to catch accidental use of the caller's config. The proof must create its own config inside the temporary home.
