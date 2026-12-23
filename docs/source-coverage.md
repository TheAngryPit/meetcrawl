# What a MeetCrawl backup can recover

A backup contains captured data. Check `meetcrawl status --coverage` for gaps before relying on it. A complete file scan covers only the selected account, folders or date range. An original can be a structured API record, a summary or an exported document. It need not contain the recording.

## Source boundaries

Use the [capture commands](../README.md#keep-recordings-and-attachments) separately from transcript sync. The eleven transcript APIs support [resuming a scan](../README.md#resume-a-transcript-scan).

| Sync source | Input and additional files | What to check |
| --- | --- | --- |
| `openwhispr` | Local SQLite transcriptions and a separate folder for retained audio | Deleted audio and files outside the selected folder are absent. |
| `gmeet` | Drive transcripts, MP4s and optional PDFs under selected roots | Verify folder scope and permissions. Unrelated videos can be included. The privacy rule uses `gmeet-gemini`. |
| `export-file` | Exported text and a separate pass for local files | Only the supplied files are available. Refresh the exports yourself. |
| `grain` | Transcript API and MP4 downloads | A recording can exist without a transcript. Check failed downloads separately. |
| `granola` | Transcript API, cloud summaries, images and a local file folder | Private notes require explicit inclusion. The cloud note pass does not recover audio. |
| `granola-mcp` | Recent summaries through a dedicated MCP client | The rolling window excludes older history. Keep historical CSV exports separately. Pending and unlisted cache files are outside backups. |
| `fireflies` | Transcript API, audio and video | Check both media types. One may be unavailable. |
| `fathom` | Transcript API and downloadable video or audio | Availability depends on access to the recording. |
| `krisp` | Transcript API, cloud notes and local meeting folders | Local export only covers new meetings after activation. Supply older files separately. |
| `circleback` | Transcript API and MP4 downloads | Check for unavailable recordings and expired links. |
| `tldv` | Transcript API and MP4 downloads | Large listings require smaller time ranges. Investigate incomplete scans. |
| `pocket` | Transcript API and audio downloads | Confirm audio access separately from the transcript. |
| `zoom` | Cloud VTT and MP4 files for one user and date range | Repeat each historical range. Local recordings are outside the cloud scan. |
| `teams` | Graph transcripts and recordings for configured meeting IDs | Missing IDs stay invisible. Recording access may require the organizer. |
| `otter` | Visible conversations, transcript text and MP3 files | Check skipped transcripts and missing audio. Summaries and action items are excluded. |
| `foresight` | One note per top-level Markdown export | A combined export stays together. Attachments and the app database are excluded. |
| `openclaw` | Exported session metadata, transcript and available summaries | Export the session folders before importing. |
| `chatgpt-meetings` | Completed bridge export with readable notes and available transcripts | Refresh the bridge export in a connector-enabled runtime. |

The [scheduler](../README.md#scheduled-backups-to-a-mounted-volume) can reimport existing local meeting exports. It cannot refresh those exports at the provider. Keep the recovery key separate from the replica and test restoration before retiring a source.

## Reproduce the audit

Run `scripts/proof.sh` from a clean checkout. The [combined recovery test](../scripts/check_recovery.py) fills all 18 sources with synthetic records, creates one encrypted backup and restores it into an empty home. It compares coverage, archive tables and index contents, exports each source and verifies original IDs, revisions and hashes. After reindexing with all sources restricted, the MCP meeting list must be empty while the local meetings remain.

Separate probes exercise provider downloads, interrupted scans, scheduled replication and corrupt backups. These fixtures cannot establish access to a particular account, completeness of its history or recovery on a second physical machine.
