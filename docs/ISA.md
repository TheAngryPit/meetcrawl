# meetcrawl: ideal state

Confirmed by the owner on 2026-12-08. [SPEC.md](SPEC.md) says how meetcrawl is built. This file says what done looks like and how each claim is checked. When the two disagree, stop and settle it with the owner before changing code.

## Ideal State

### L3 · One sentence

meetcrawl gives its owner and the owner's agents one local, searchable record of every meeting, whatever tool recorded it, without ever writing to a source or letting a private meeting out.

### L2 · Summary

One command syncs every configured source into a local SQLite index that the owner searches and agents read over MCP.

- No source is ever written to. A sync against a read-only source directory succeeds and leaves every source file byte-identical.
- `restricted` meetings never reach an agent unless config allowlists them, and no meeting leaves the machine.
- Every stored answer traces back to its source, the source revision and a content hash.
- A new source is one adapter registered in `internal/adapters/registry`. The index, the CLI and the MCP surface do not change.

### L1 · Full articulation

The owner records meetings in several tools (OpenWhispr, Google Meet with Gemini, exported files, and API services such as Granola or Fireflies). meetcrawl copies each into its own private archive, joins them into one meeting per real event, and answers questions about them locally. Agents get a read-only MCP that marks every result as untrusted data and logs each read with a hash of the query, never the query text. Unknown source formats fail closed with `unsupported_schema` instead of guessing. All tests and proofs run on synthetic fixtures with no real person or meeting in them.

## Criteria

Each criterion names the probe that would prove it false. `proof.sh N` means check N in `scripts/proof.sh` (SPEC section 9).

| ID | Criterion | Probe |
|---|---|---|
| ISC-1 | Sync never writes to a source. | `proof.sh 5` (sha256 before and after). Sync against a `chmod 0555` source directory exits 0 with the files unchanged. |
| ISC-2 | No copy of a live source stays in the cache after a sync. | After sync, `source-snapshots/` under the cache dir holds no files. |
| ISC-3 | `restricted` meetings stay out of every MCP tool unless allowlisted. | `proof.sh 4` and `scripts/proof_mcp.go`. |
| ISC-4 | Every MCP text result starts with the untrusted-content line, and every call adds exactly one `read_log` row holding a query hash. | `proof.sh 4`. `read_log` has a `query_hash` column and no query text column. |
| ISC-5 | Archives, index and config files are mode 0600 inside 0700 directories. | Walk the data and config roots after `init`, `sync` and `index` on the default macOS and XDG paths. |
| ISC-6 | Deleting the index and rebuilding gives the same rows. | `proof.sh 5` (ordered row-dump hash). |
| ISC-7 | An unknown source schema exits non-zero with `unsupported_schema`. | `proof.sh 7`. |
| ISC-8 | One fixture meeting seen by two sources becomes one `meeting_id`; an unmatched note becomes `adhoc:`. | `proof.sh 2`. |
| ISC-9 | No package imports `crawlkit/remote`, and the manifest is a valid `crawlkit.control.v1`. | `proof.sh 6`. |
| ISC-10 | The repo tracks no secret and no real meeting data. | `scripts/hygiene.sh` and `gitleaks` over the full history. |
| ISC-11 | Every shipped function is reachable from the binary. | `make deadcode` (`deadcode ./...` prints nothing). |

## Anti-criteria

- A sync, index or MCP call that opens a source for writing.
- A test or fixture that holds a real name, meeting or credential.
- An adapter change that has to touch the index, the CLI command list or the MCP tools.
