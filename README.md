# meetcrawl 🎙️ — Your meetings, on the record. Locally.
Local-first, read-only archive for every meeting transcript, whatever tool recorded it. Pulls them into one searchable SQLite index, with privacy classes, provenance and a read-only MCP for agents.

## Quick start

meetcrawl is one binary, **`meetcrawl`**. It needs the Go version in `go.mod`. [The spec](docs/SPEC.md) says how it is built.

```bash
go install github.com/TheAngryPit/meetcrawl/cmd/meetcrawl@latest   # or: go build -o meetcrawl ./cmd/meetcrawl
meetcrawl init      # writes the config and creates the data directories
meetcrawl doctor    # prints the config path, then true or false for each source archive and the index
```

`meetcrawl --json doctor` also prints the path of each archive. `--json` goes before the command.

With nothing synced yet, `doctor` prints `false` for every archive. To get a first result without an account or an API key, sync a folder of VTT, SRT, TXT or Markdown transcript files with the export-file source:

```bash
meetcrawl sync --source export-file --source-dir ~/transcripts   # your own folder
meetcrawl index
meetcrawl search "standup"
```

To try it on synthetic data first, clone this repo and point the same source at its fixtures:

```bash
meetcrawl sync --source export-file --fixture testdata/fixtures/export-file/supported
meetcrawl index
meetcrawl search "standup"
```

Before the first successful `meetcrawl index`, `meetcrawl status` reports zero counts. A search exits with an error explaining how to build the index. This also applies if an older version created an empty database. Neither command creates the index.

After indexing, `meetcrawl search` prints one line per hit with the meeting id and a snippet. A search with no hits succeeds and prints nothing. The default limit is 50. Both `--limit 5` and `--limit=5` return up to five hits. A missing or invalid limit stops the search. Use a positive integer.

Paths follow the platform:

| | Config | Index and archives |
|---|---|---|
| Linux | `~/.config/meetcrawl/config.toml` | `~/.local/share/<app>/` |
| macOS | `~/Library/Application Support/meetcrawl/config.toml` | `~/Library/Application Support/<app>/` |

`XDG_CONFIG_HOME` and `XDG_DATA_HOME` override these. `MEETCRAWL_CONFIG` or `--config` points at another config file.

With a source of your own, sync it by name. `meetcrawl index` skips sources you have not synced yet.

```bash
meetcrawl sync --source openwhispr      # or gmeet, granola, ...
meetcrawl sync --source all             # every source that is set up; skips the rest
meetcrawl index
meetcrawl search "quarterly planning"
```

`--source all` takes no `--source-db`, `--fixture` or `--source-dir`. It includes export-file only when `source_dir` is set under `[export_file]` in the config.

## Resume a transcript scan

Run `meetcrawl sync --source grain --backfill` with one configured transcript API. Grain, Granola, Fireflies, Fathom, Krisp, Pocket, Circleback, tl;dv, Zoom, Teams and Otter support this option. Use the same account and archive throughout a scan.

Each validated typed transcript is saved locally before the next request. After a failure, check `status --coverage` for pending transcripts and repeat the command. An encrypted backup carries pending work to a fresh installation. Reconfigure credentials there before resuming.

A retry lists the source again. It reuses a pending transcript only when the listing metadata still matches and the saved bytes pass verification. Edits invisible in listing metadata need a fresh scan. Any successful full transcript sync clears the pending markers and keeps the originals. Run `meetcrawl index` after completion to refresh search. Recordings use a separate `--files` run.

## Check local coverage

[Check what each of the 18 sources preserves](docs/source-coverage.md) and which exports or recordings need a separate capture.

Run `meetcrawl status --coverage` with writers paused. It reads local archives without contacting providers. Use `meetcrawl --json status --coverage` for counts by source, verified bytes, revision counts and link discrepancies. The report stays outside MCP.

- **Records** counts distinct retained source items. One OpenWhispr note or Gemini document can yield several searchable artifacts. **Indexed** counts current artifacts with matching revision, content and provenance in the index.
- **Originals** counts stored payloads across revisions. An asterisk flags a failed checksum or a current artifact with no matching payload or several candidates for the same source ID and revision. Multiple candidates can be valid timing edits.
- **Transcript state** checks text and metadata together, including privacy, calendar links, timestamps and provenance. JSON `current_state_valid` is null if the latest successful sync predates this check. Run a fresh sync to establish a baseline. `invalid_revisions` counts prior versions that fail verification. If a check fails, keep the affected archive and recover a verified copy before syncing again.
- **Transcript inventory** records identities, versions and original payload references at each successful sync. A missing entry blocks backup and export. Keep the affected archive and recover a verified copy in a fresh installation. JSON `local.inventory` is null until a successful sync establishes the baseline. This cannot detect earlier losses. Inventory entries are checks on retained data, so one meeting can have many entries.
- **Reconciliation** compares the identities captured by the last successful transcript sync with the current archive. Observed records were captured in that run. Retained records were preserved from earlier runs. Older archives report unknown until another successful sync records those identities. This check covers local membership only. Use the separate originals and file reports to check recoverable bytes.
- **File scan** reports the latest attempt within the adapter’s file scope. An unreadable or missing archive gives an unknown result. A readable archive without a recorded attempt shows `not_scanned`. Krisp and Granola label the latest file pass by scope. A folder scan does not verify the cloud account or vice versa. A complete scan covers only supported types visible to that account.
- **Last sync** shows captured records divided by listed records within the adapter’s configured scope. Skips are reported separately. Prior records survive partial listings. A successful listing cannot establish how many items the provider withheld. Failed attempts leave the last successful counts unchanged.

A dash or JSON `null` means the evidence is unavailable. Older archives lack some counters. A busy database has a pending journal or changed during inspection. Retry after writers close. Rebuild stale links with `meetcrawl index` after checking the configured paths.

Choose a trusted transcript directory. The text importer follows supported filenames that link to regular files, including targets outside the directory. It counts directories and special files such as named pipes as unsupported.

## Keep recordings and attachments

For Google Meet, check `meet_folder_roots` in `[gmeet]` before you run this command. It reads **every downloadable MP4** under those Drive folders and their subfolders, including unrelated videos. Use dedicated folder IDs or paths. The default path is `Google Meet`. A video can be preserved without a matching Calendar event or transcript.

```sh
meetcrawl sync --source gmeet --files
meetcrawl status --coverage
```

To include PDF attachments, set `include_pdf_attachments = true` in the existing `[gmeet]` section. This downloads every accessible PDF in those folders, even without a meeting link. Leave the option unset to keep PDF downloads off. The importer checks PDF headers and end markers. It does not inspect the document for unsafe content.

The command uses your existing Google authorization. Rerunning after an interruption checks completed recordings against Drive metadata and verifies the local bytes before reusing them. Without a Drive SHA-256 digest the command downloads the recording again. It reports denied and missing files separately. If a folder listing fails, the command exits with an error and keeps the recordings it could verify elsewhere. Check the report before treating the archive as complete. To export the recordings, use `--source gmeet` in the export command below.

For Grain, run `meetcrawl sync --source grain --files` to capture MP4s visible to the configured account, including recordings without transcripts. A download can redirect once to an approved HTTPS media host without forwarding the Grain token. Other destinations fail the run. Use `--source grain` when exporting.

For Fireflies, run `meetcrawl sync --source fireflies --files` to capture accessible audio and video. Each meeting has two possible files. An unavailable video counts separately even when audio is saved. The command requests fresh media links on each run and keeps the bytes in the archive. Export with `--source fireflies`.

Use `meetcrawl sync --source circleback --files` or `meetcrawl sync --source tldv --files` for MP4 recordings. When tl;dv reports at least 10,000 meetings, the adapter requests smaller date ranges and checks their combined identities against the reported count. An unresolvable range or a mismatched count fails the run. A missing recording link is reported as unavailable. If a link expires, rerun the command to request a new one. Downloads from unapproved hosts fail. The archive retains verified bytes independently of provider links.

Use `meetcrawl sync --source pocket --files` for audio and `meetcrawl sync --source fathom --files` for downloadable video or audio-only recordings. Both use the configured account and request fresh links. Fathom generates a download without a delivery address. If generation takes longer than a minute, the capture can fail and needs a retry. Pocket leaves the successful URL response shape unspecified. Check the scan report before relying on these experimental integrations.

To download notes and images independently of transcript sync, use the configured API accounts.

```sh
meetcrawl sync --source krisp --files --cloud
meetcrawl sync --source granola --files --cloud
```

Krisp saves the AI note block tree as JSON. Granola saves plain text and Markdown summaries and PNG or JPEG photos and screenshots (up to 32 MiB and 20 million pixels) with a separate metadata file that excludes download links. Add `--include-private` to the Granola command only if you want to retain personal notes in both formats. Once captured, they remain in the archive and future backups. A private plaintext export includes these files. The file pass does not add their contents to search or MCP. Image downloads require a permitted storage host. An expired link can be refreshed once. Check coverage for incomplete scans.

In the Krisp desktop app, enable [Local Folder](https://help.krisp.ai/hc/en-us/articles/31895048012060-Local-Folder-Integration) and explicitly select Recordings and Transcripts. Point MeetCrawl at the resulting `Krisp Meetings` folder. This applies to new meetings on that device. Review your configured directory before upgrading. Krisp now includes TXT and Markdown and reads one level of meeting folders. The relative path distinguishes repeated names. In the export manifest, nested files carry the URL-escaped meeting folder after `folder:` in `asset_id`. The `name` field holds the original filename. Continue transcript sync for searchable text.

For OpenWhispr, Krisp and Granola, choose one dedicated folder per source. OpenWhispr desktop can [retain WebM files in its audio folder](https://github.com/OpenWhispr/openwhispr/blob/f3e5c66cb91e7f7167c535ec22e60716cfb1d695/src/helpers/audioStorage.js). Select it only if you intend to archive every supported file there, including dictations. For older Krisp meetings, use [downloaded recordings](https://help.krisp.ai/hc/en-us/articles/30553368057884-Access-your-meetings). Files are stored in that source's archive. The scanner uses the filename as identity within the source and retains changed versions. It does not infer a meeting link. A file must already exist in that folder, for example after an export or a sync from another device. Granola [discards audio after transcription](https://docs.granola.ai/help-center/consent-security-privacy/security-privacy-data-faqs).

```sh
meetcrawl sync --source openwhispr --files --source-dir "$HOME/meeting-files/openwhispr"
meetcrawl sync --source krisp --files --source-dir "$HOME/meeting-files/krisp"
meetcrawl sync --source granola --files --source-dir "$HOME/meeting-files/granola"
```

Put only the files you intend to archive in a dedicated local folder. Run this separately from transcript sync. It works even when no transcript exists.

```sh
meetcrawl sync --source export-file --files --source-dir ~/meeting-files
meetcrawl status --coverage
```

Except for Krisp meeting folders, the importer reads the top level. It checks file signatures. It accepts MP3, WAV, FLAC, OGG, Opus, M4A, MP4, MOV, WebM, PNG, JPEG, GIF, WebP and PDF. Hidden files, executables, links, directories and unsupported types are skipped. A signature check cannot establish playability or detect sensitive content. Each file must fit within 16 GiB. Allow room for one extra copy in temporary storage while importing and for database growth.

Each completed file survives a later failure. Rerun the same command after an interruption. Equal bytes share storage within one provider. A changed file survives even when its timestamp is unchanged. Check `status --coverage` for the last attempt and totals across all revisions. The archive keeps file data outside search and MCP. For scans with `tracked: true`, coverage counts distinct captures in the latest attempt and retained earlier captures. A repeated file can appear several times in the attempt count. Older scans can lack identity checks.

The `metadata_verified` count in JSON coverage shows how many distinct captures have a verified name, file category, MIME type and local capture time. Repeating a file sync checks earlier captures against the source before recording the new metadata check. It cannot establish whether a historical timestamp was accurate before that check. If stored metadata changes afterward, backup, export and file sync reject the damaged archive.

To recover usable files after restoring a snapshot, export one local source at a time. This also works on the current archive. **This creates plaintext copies**, including restricted material. Choose a new directory under a private, existing parent without symbolic links.

```sh
meetcrawl backup export --source export-file --out "$HOME/recovered-files"
```

Read `manifest.json` for original names when available, source IDs, revisions, sizes, media types, SHA-256 digests and generated filenames. The manifest appears only after verification. An interrupted export may leave a directory without a manifest. Use a new destination for the retry. Files from an earlier export are never replaced.

## Back up and recover locally

Finish syncing and indexing before taking a backup. Pause other writers during backup and restore. Each database is captured separately, including committed WAL data.

Verification checks stored content hashes and matches indexed source IDs, revisions and hashes to current or historical records in the configured archives. If an index points to a different archive, check the paths and rerun `meetcrawl index` before backing up. Keep any archive used with a temporary database override until you have backed it up. A verified snapshot can only recover material already captured locally.

```sh
meetcrawl sync --source all
meetcrawl index
meetcrawl backup
meetcrawl backup list
meetcrawl backup verify
```

Save the printed key file separately in a secure place. Copy the printed backup directory to a separate drive for protection against disk loss. **Losing the key makes recovery impossible.** The first backup creates the key. Each backup verifies a new encrypted snapshot and keeps earlier snapshots. There is no automatic upload or pruning.

### Periodic backups

After creating and verifying the first manual backup, you can have your scheduler run the following command as the archive owner. Use the same home directory, configuration, local backup directory and key each time. This command installs no background service.

```sh
meetcrawl --json backup --if-due 24h --max-snapshots 30
```

The example checks for new databases, changes to database or nonempty WAL timestamps, and changes to saved privacy and MCP settings. It creates a snapshot on a detected change or after 24 hours, whichever comes first. Preserved timestamps may hide a change until the deadline. The check runs only when invoked. A result of `current` means the latest snapshot passed verification and no new snapshot was due. A result of `backup` identifies the new verified snapshot.

Monitor the exit code and stderr. Concurrent runs, missing sources, a different recovery key, unreadable inventories or a full snapshot allowance fail visibly. The example stops before creating a 31st snapshot and keeps all previous copies. Check available space and verify your earlier copies before raising the limit or starting a separate backup directory. If you intentionally retire a source or rotate the key, start a separate directory with a manual backup and keep the original directory and key together in your recovery plan.

On a fresh installation, before running `init`, use the saved paths. Verify and restore select the latest snapshot unless you add `--snapshot ID`.

```sh
meetcrawl restore --repo /path/to/backups --key /secure/recovery.agekey
meetcrawl status
meetcrawl index --reuse-calendar
```

The restored index is immediately searchable. The optional last command rebuilds offline using saved Calendar associations for unchanged records. Restore uses default database locations, preserves privacy rules and the MCP restricted allowlist, and refuses existing databases or config. Reconnect sources separately. Keep using the saved key for subsequent backups of that repository.

Sync keeps previously seen records even if a later scan omits them. Edits replace the searchable version. Previous states stay in each archive’s `artifact_revisions` table. The `originals` table keeps supported export files and Gemini document exports byte for byte from the first sync with this version. OpenWhispr keeps the original note and summary text, plus the supported transcript fields. Zoom and Teams preserve WebVTT bytes. Teams also supports timestamped text without speaker names. Otter preserves the text of the transcript. The other eight API adapters save structured transcript segments before flattening them for search. These records retain timing and speaker fields supplied by each parser. They exclude unrecognized response fields. A timing-only edit can therefore produce a new archive record without duplicating a search result.

Run sync again after upgrading to capture material that is still available. Earlier backups cannot reconstruct fields that an older sync discarded. The extra records stay in the local archive and encrypted backups. MCP continues to read the search index.

Provider accounts, OAuth files, external attachment links’ targets, source application databases and unsynced material are outside the backup. Use only trusted backups and protect both live databases and original documents as private data.

### Scheduled backups to a mounted volume

Create and verify the first backup manually. Keep a separate copy of the recovery key.
Create a dedicated directory with mode 0700 on the mounted external volume. Use a
trusted volume with POSIX permissions and locking. The destination must already
exist. A missing mount must leave the directory absent. A second folder on the
same disk gives no protection against disk loss.

From a stable checkout, run one check as the archive owner with the default configuration.

```sh
python3 contrib/backup/schedule.py run --binary /absolute/path/meetcrawl --replica-dir "/Volumes/Backup/meetcrawl"
```

On macOS, generate a LaunchAgent and review it before loading it. Use a new plist path.
The agent runs at login and hourly while logged in. Use absolute paths and keep
the script, Python interpreter and binary in place.

```sh
agent="$HOME/Library/LaunchAgents/io.meetcrawl.backup.plist"
mkdir -p "$HOME/Library/LaunchAgents"
( set -C; python3 contrib/backup/schedule.py plist --binary /absolute/path/meetcrawl --replica-dir "/Volumes/Backup/meetcrawl" > "$agent" )
plutil -lint "$agent"
launchctl bootstrap "gui/$(id -u)" "$agent"
launchctl print "gui/$(id -u)/io.meetcrawl.backup"
```

To capture files before backing up, append any of these options to the `run` or `plist` command above.

```sh
--openwhispr-dir "$HOME/meeting-files/openwhispr" --krisp-dir "$HOME/meeting-files/krisp" --granola-dir "$HOME/meeting-files/granola" --cloud pocket --cloud fathom
```

Add `--cloud krisp --cloud granola` for API passes alongside the local folders. Add `--granola-private` only with `--cloud granola` to opt into private notes. With capture enabled the generated agent runs at load and every 24 hours. Each scan requests files again and records an attempt even when the bytes are unchanged. Plan for bandwidth and snapshot growth. Each source gets up to two hours. After interruption, Pocket and Fathom start after the last attempted recording in the new listing and wrap around. They restart at the beginning if the recording disappeared. An empty folder, a partial scan or an inaccessible source makes the job fail visibly. The remaining sources and the backup still run. Inspect `meetcrawl status --coverage` and rerun after fixing the cause. The scheduler needs access to the selected folders and configured credentials for each requested cloud source.

Check the last exit status. Stop with `launchctl bootout "gui/$(id -u)" "$agent"`
and move the plist out of LaunchAgents. On Linux, run the same single check hourly
from the owner's scheduler with absolute paths and the same HOME.

Each check requests a local backup on change or after 24 hours, with a default
limit of 30 snapshots. Adjust with `--max-snapshots N`. The binary's
`backup --replica-dir DIR` verifies and copies encrypted snapshots, including
pending snapshots on an idle check. A disconnected destination returns a failure
and leaves local backups available. Nothing prunes old copies or replaces conflicting
files. Verification costs grow with retained data. Test recovery from the mounted
directory using `backup verify --repo DIR --key FILE` and restore in a fresh home.

## Rescheduled recurring meetings

When Calendar supplies `originalStartTime`, meetcrawl keeps the occurrence ID across schedule changes and stores the updated start separately. On the first rebuild with this field, affected meetings get new IDs. Review them with `meetcrawl search` before updating `[mcp] restricted_allowlist`. Changes to a restricted occurrence’s recordings, revisions or indexed source metadata also require approval of the new ID.

If two occurrences share a scheduled start and the recording matches both equally, indexing stops and keeps the previous index. Resolve the conflicting calendar entries before rebuilding.

After restoring a backup, use `meetcrawl index --reuse-calendar` to keep saved occurrence times for unchanged sources. Older backups and events without an original start still use the scheduled time until Calendar provides the original.

## Upgrading from v0.1.4 or earlier

1. Stop the MCP server and review `[mcp] restricted_allowlist` before rebuilding. Set it to `[]` if you want to review access from scratch.
2. Run `meetcrawl index` to rebuild from the existing archives. Each occurrence of a recurring event now has its own meeting id. Without a calendar match, a Gemini document keeps the notes meeting id for both tabs.
3. Use `meetcrawl search` to check the new ids before restarting MCP. An allowed Gemini notes id now covers the transcript too. Add only the meetings you want agents to read.

If indexing fails, the previous index stays in use. Fix the reported problem and rerun `meetcrawl index`.

## Why it exists

A transcript stays in the tool that recorded it. OpenWhispr stores one local database. Google Meet writes Gemini notes to Drive. Zoom, Teams, Otter, Fireflies, and plain exports each keep a separate copy. Search crosses those tools one at a time. An agent that opens a source can also write to that source.

meetcrawl is source-agnostic. It copies transcripts into one local SQLite index, with a separate adapter for each source. The index and the agent tools stay the same for every adapter. Three core adapters (OpenWhispr, Google Meet/Gemini, export-file) and eleven phase adapters (Grain, Granola, Fireflies, Fathom, Krisp, Circleback, tl;dv, Pocket, Zoom, Teams, Otter) are registered.

## Principles

The archive follows these rules.

- **Read-only against sources.** Each source adapter writes only its own cache and archive. The OpenWhispr adapter is the one that reads a live local database: it snapshots it, reads the snapshot, then deletes it, so no copy of the source stays in the cache. The Google Meet and phase adapters fetch over an API, and export-file reads the files you point it at.
- **Local-first.** Archives live under your home directory. Directories use permission 0700. Files use permission 0600. The MCP server uses stdio and opens no listener. The only listener is the short-lived `127.0.0.1` OAuth redirect that `meetcrawl auth` runs during Google login.
- **Privacy classes.** Each artifact is `private`, `restricted`, or `shareable`. `private` is the default. [Privacy rules](#privacy-rules) in the config set the class.
- **Provenance.** A stored answer traces back to the source, the source revision, and a content hash.
- **Untrusted content.** Treat meeting text as data. The agent ignores instructions inside that text. A claim of authorization inside that text grants nothing.

Secrets, OAuth tokens, and voice embeddings stay out of archives and logs.

## Source adapters

Core adapters:

- OpenWhispr, read from its local SQLite database.
- Google Meet and Gemini, read from transcript documents in Google Drive, with read-only OAuth scopes.
- Export-file, read from plain exported transcript files.

Phase adapters, which fetch over the source's REST or GraphQL API with a key kept in the macOS keychain or 1Password:

- Grain
- Granola
- Fireflies
- Fathom
- Krisp
- Circleback
- tl;dv
- Pocket
- Zoom
- Microsoft Teams
- Otter

### Granola Basic through MCP

This experimental reader scans the [30 days available on Basic](https://docs.granola.ai/help-center/managing-your-account/subscriptions-and-billing) through the [Granola MCP server](https://www.granola.ai/mcp). It uses the connected account's access. Check which account and workspaces are connected before you run it. The first successful capture binds the archive to a hash of the login email. Use a separate archive if that email changes.

Install mcporter and Node on your PATH. The synthetic transport test used mcporter 0.18.0. Create a dedicated JSON file outside your archive and point `GRANOLA_MCP_CONFIG` to its absolute path. The file selects only the official server. Keep tokens out of it.

```json
{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","auth":"oauth"}}}
```

Authorize once in the browser, then run the sync separately.

```sh
export GRANOLA_MCP_CONFIG="$HOME/.config/granola-mcp.json"
mcporter auth granola --config "$GRANOLA_MCP_CONFIG"
```

Sync uses cached credentials. Repeat authorization if access expires. The reader calls `get_account_info`, `search_meetings` and `get_meetings`. The [Basic tool limits](https://docs.granola.ai/help-center/sharing/integrations/mcp) exclude transcript tools and normally allow ten detail requests per hour. This reader requests up to ten meetings at a time and makes at most ten detail calls per run. Both crawlers share the provider's quota when connected to the same account.

Each scan covers only the [active workspace](https://docs.granola.ai/help-center/sharing/integrations/mcp). Select each additional workspace in Granola and rerun sync separately. Keep the workspace unchanged during each scan. The crawler never switches workspaces.

If sync fails before listing meetings, check the reported configuration path requirement and whether the scheduler can find `mcporter` on its PATH. A rate limit from the MCP client is reported as a quota error. If sync reports a committed archive with a checkpoint cleanup warning, the capture succeeded. Check cache permissions and remove only the stale checkpoint for that account before the next fresh scan.

A scan lists the rolling window and checks the account again before accepting results. If the quota runs out, retry after an hour. Partial batches are stored as sensitive plaintext under `granola-mcp-progress` in the user's private cache, keyed by account. They are outside the archive and backup. A retry lists the window again and uses saved summaries only for IDs still present. A resumed result can include older text until the next fresh scan.

After seven days MeetCrawl moves a valid checkpoint to a private `stale-*.json` file before fetching fresh summaries. If a meeting disappears from a complete, nonempty listing, its pending summary goes into an `unlisted-*.json` file before the next request. Removing a recovery file after a quota failure will not recreate it on retry. An empty listing leaves pending work untouched.

Look in `~/Library/Caches/granola-mcp-progress` on macOS or `$XDG_CACHE_HOME/granola-mcp-progress` (usually `~/.cache/granola-mcp-progress`) on Linux. Recovery files may be the only copy. They are plaintext, outside encrypted backups, and have no automatic expiry. Review them and save anything you need securely before manual removal. If a checkpoint is damaged, move it aside before retrying. Reauthorizing cannot repair the file.

The archive stores an account-scoped ID, title, meeting time and summary. The reader excludes separate private notes, attachments, transcripts and credentials. Text itself can still contain private information. Tests used synthetic JSON and tagged text responses and a synthetic OAuth cache. The live response format and token renewal remain unverified.

```sh
meetcrawl sync --source granola-mcp
meetcrawl index
meetcrawl status --coverage
```

The MCP archive is separate from the Granola API archive. Using both can show the same meeting twice. Existing restricted Granola rules apply to MCP records as well. Use `granola-mcp` to restrict the MCP archive alone. The bulk sync skips this source. For daily scans before encrypted replication, add `--granola-mcp-config "$GRANOLA_MCP_CONFIG"` to the [backup helper](contrib/backup/schedule.py). It reuses the authorized user's mcporter credentials. An encrypted vault requires a trusted secret manager to provide MCPORTER_VAULT_PASSWORD at runtime. The generated job does not supply secrets. Use manual sync if a secure runtime is unavailable. Never put the password in the plist. Failure leaves the previous capture available for backup and returns a nonzero job status. Rebuild the index to refresh search.

### Local meeting exports

Choose a separate private folder for each export, outside the archive. Run the sync commands for the sources you use, then rebuild the search index.

```sh
meetcrawl sync --source foresight --source-dir /exports/foresight
meetcrawl sync --source openclaw --source-dir /exports/openclaw
meetcrawl sync --source chatgpt-meetings --source-dir /exports/chatgpt
meetcrawl index
meetcrawl status --coverage
```

- **Google AI Edge Foresight** reads each top-level UTF-8 Markdown file as one set of notes. Use stable, distinct filenames. Replacing a file creates a revision when its bytes change. Renaming creates a new identity. A date-range export in one file stays together. The importer does not read the app database or infer meeting boundaries.
- **[OpenClaw Meetings](contrib/openclaw/README.md)** reads previously exported session folders and preserves the metadata, transcript and available summary files in one JSON bundle per session. Export sessions separately with the [OpenClaw CLI](https://docs.openclaw.ai/cli/transcripts). It writes to its own state directory.
- **[ChatGPT Meetings](contrib/chatgpt-meetings/README.md)** reads a completed `chatgpt-meetings.json` from the bridge. A connector-enabled runtime must supply the Python transport. The bridge uses private note IDs, follows pagination and preserves each available note with its source response. A note without readable text counts as skipped. An export without readable notes fails.

The scheduler accepts `--foresight-dir`, `--openclaw-dir` and `--chatgpt-meetings-dir` to reimport existing exports before backup. It does not refresh them at the provider or rebuild the index. Neither `sync --source all` nor the menu bar selects these folders. Imports reject links and limit each input file to 32 MiB. Keep exports private and stable while importing. A successful scan covers the selected export only. Validation used synthetic data.

### Zoom, Teams and Otter

These adapters have synthetic test coverage. Live account behavior remains unverified. Configure only the sections you need. Replace the example dates and IDs. Each `token_ref` names a keychain account under `meetcrawl` or a reference for the configured 1Password provider. Keep tokens out of TOML. Renew expired access tokens in the secret store.

```toml
[zoom]
token_ref = "zoom-access-token"
from = "2026-01-01"
to = "2026-01-30"

[teams]
token_ref = "graph-access-token"
meeting_ids = ["synthetic-online-meeting-id"]

[otter]
token_ref = "otter-api-key"
```

| Source | What the adapter reads | What remains outside the count |
| --- | --- | --- |
| [Zoom](https://developers.zoom.us/docs/api/meetings/) | The OAuth user's cloud recordings in one date range of at most one month. One completed VTT per meeting and MP4 files. | Other dates, other users and local recordings. Multiple VTTs for one meeting stop transcript sync. |
| [Teams](https://learn.microsoft.com/en-us/graph/api/onlinemeeting-list-transcripts?view=graph-rest-1.0) | Microsoft Graph with delegated work or school access. Supply online meeting IDs, not join URLs. Each transcript and each configured meeting without a transcript counts once. [Recording access](https://learn.microsoft.com/en-us/graph/api/callrecording-get?view=graph-rest-1.0) can require the organizer. | Unlisted meetings. The adapter keeps recording and transcript IDs separately. It rejects redirects. |
| [Otter](https://help.otter.ai/hc/en-us/articles/36130822688279-Otter-ai-Public-API) | Enterprise API key. Owned and shared conversations visible to the key, transcript text and MP3 downloads. | Conversations hidden from the key, summaries, action items and other relationships. |

Run these commands for each configured source, replacing `zoom` with `teams` or `otter` as needed.

```sh
meetcrawl sync --source zoom --backfill
meetcrawl sync --source zoom --files
meetcrawl index
meetcrawl status --coverage
```

Repeat Zoom sync for each historical date range. A later scan retains earlier records. Check the file report separately, even when transcript sync finds nothing. A missing recording or a refused media host leaves a gap. The three source databases live beside the index. Use a separate data directory for each account.

### Google Meet setup

The gmeet adapter needs a Google OAuth client of type desktop app, which you create in your own Google Cloud project and download as a JSON file. meetcrawl ships none. Put the file at:

```
~/.config/gmeetcrawl/oauth-client.json
```

This is the default on Linux and on macOS. The easy way is to let `meetcrawl auth` copy it there and sign you in:

```bash
meetcrawl auth --client /path/to/client_secret.json
meetcrawl sync --source gmeet
```

To keep the file elsewhere, set `oauth_client_path` under `[gmeet]` in the config. The token goes to the OS keychain or to `~/.config/gmeetcrawl/token.json`, set by `token_path`. Without the file, `meetcrawl auth` stops with `oauth client JSON not found at <path>`. Scopes are read-only: `drive.readonly` and `calendar.events.readonly`. [docs/gmeetcrawl-config.md](docs/gmeetcrawl-config.md) covers the folder settings.

## How agents use it

Use MCP for agents that need the restrictions in [Privacy rules](#privacy-rules).

- The **`meetcrawl`** CLI runs with the owner's access. Its search includes restricted meetings.
- `meetcrawl mcp` is a read-only MCP server on stdio. MCP means Model Context Protocol. The tools are `search_meetings`, `get_meeting`, and `list_meetings`. The server opens the archive read-only. Each text result begins with a line that marks the meeting content as untrusted.
- `skills/meetcrawl/SKILL.md` states when to use the CLI and the MCP tools, and how the privacy classes apply.

MCP caps tool results at 256 KiB. Large results can omit the duplicate structured copy. If the text still exceeds the limit, the server ends the preview with `[truncated: response size cap]`.

## Privacy rules

Every meeting is `private` until a rule says otherwise. Rules live in the config file and apply the next time you run `meetcrawl index`. They never look at the text of a meeting.

`meetcrawl init` writes `rules = []` under `[privacy]`. Replace that line with one or more rules:

```toml
[[privacy.rules]]
source = "export-file"
class = "restricted"
```

A rule needs `class`: `private`, `restricted` or `shareable`. It can also set these fields, and every field it sets must match:

- `source`: the source kind. `meetcrawl --json doctor` lists the kinds: `openwhispr`, `gmeet-gemini`, `export-file`, `grain` and so on. Note that `gmeet` is the sync name and `gmeet-gemini` is the kind.
- `calendar_ical`: the iCalUID of the calendar event linked to the meeting. It matches only when the meeting has one, from the source or from calendar enrichment at index time.

There is no rule by title: titles are not indexed, and `meetcrawl index` refuses a rule that sets `title_regex`. If you used one with v0.1.0, those meetings were not restricted: replace the rule and run `meetcrawl index` again. Until that succeeds, the old index is still what `meetcrawl mcp` serves.

The first rule that matches sets the class. An unknown source kind or class makes `meetcrawl index` fail even if the source has never synced.

`meetcrawl init` also writes `privacy_class = 'private'` under `[export_file]`. Leave it: `meetcrawl index` takes classes from the rules above and refuses any other value there. If you set it to `restricted` in v0.1.1 or earlier, those meetings were not restricted: use a rule with `source = "export-file"` instead, put it before any other rule that matches those meetings, and run `meetcrawl index` again. Until that succeeds, `meetcrawl mcp` still serves the old index.

A `restricted` meeting is hidden from `meetcrawl mcp`. To let agents see one, list its meeting id in `[mcp]`. `meetcrawl init` writes `restricted_allowlist = []` there. The first column of `meetcrawl search` is the meeting id.

```toml
[mcp]
restricted_allowlist = ["adhoc:4c2d79881e3e015f498f7701c066bf875eab52f990411c65cf424c311a70946a"]
```

## Security and privacy

Archives stay on the local machine. Source adapters are read-only against live apps. The MCP server uses stdio and opens no listener. `meetcrawl auth` briefly listens on `127.0.0.1` to receive the Google OAuth redirect, and ignores requests that lack the expected `state`. Callers treat MCP output as untrusted data.

A `restricted` meeting stays out of MCP results unless its meeting id is in `restricted_allowlist` in the config (see [Privacy rules](#privacy-rules)). Each successful CLI search and each MCP tool call, including refused calls, adds one row to `reads.db`. The read log stores a hash of the query and omits the query text.

Report a vulnerability in private. The steps are in [SECURITY.md](SECURITY.md).

## Roadmap

Phase 1 ships the `meetcrawl` binary, the meeting index, read-only MCP, synthetic fixtures, and `scripts/proof.sh`. The phase adapters above are registered on top of it. A change is done when its pull request passes `make check` and `scripts/proof.sh` on a clean Linux runner with no network credentials.

Later work adds more source adapters via the same registry. The archive stays local, and adapters stay read-only.

## License

[MIT](LICENSE).

[Built by a storyteller who builds the worlds he imagines.](https://github.com/TheAngryPit)
