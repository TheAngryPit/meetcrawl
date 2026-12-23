# ChatGPT Meetings export bridge

This bridge collects private notes visible to the authenticated Meetings actor and writes a directory that MeetCrawl can import. The Meetings connector is available to connector-enabled runtimes. This repository does not include credentials or an autonomous connector transport, so a runtime must provide the transport module described below. An export through a real account has not been verified.

Run the bridge with a connector-enabled transport and a new output file. The directory must already exist and should be private.

```sh
python3 contrib/chatgpt-meetings/export.py --transport /path/to/transport.py --out /private/path/chatgpt-meetings.json
meetcrawl sync --source chatgpt-meetings --source-dir /private/path
```

The transport module supplies `find_all(cursor=...)` and `fetch(note_id=...)`. It must use the signed-in actor's Meetings connector, never a shared account or a source meeting ID in place of the durable note ID. It maps each connector list response to `{"notes": [{"id": "..."}], "next_cursor": "..."}`. The final cursor is `None`. It maps each fetched response to a dictionary with `id`, `title`, `summary`, `summary_status`, `transcript`, and `transcript_status`. Include the full unmodified connector response as an additional `response` field so that the original content and metadata are retained.

For each text, use `ready` with its current string or `unavailable` with `None`. Map an unavailable Page to an unavailable summary without substituting a cached summary. Map an unavailable source transcript to an unavailable transcript. If a response cannot be mapped without guessing, fail the transport call. The bridge follows every cursor, rejects repeated cursors, duplicate IDs and mismatched fetch results, then writes a new 0600 file only after the whole collection succeeds. It does not overwrite an existing export. A connector runtime must implement the mapping against its actual responses before use.

The export is sensitive meeting data. Keep it in a private directory, use it only as input for the local archive, and manage its retention separately. Synthetic tests exercise the bridge without contacting any account.

For large collections, pass both `--start-time 2026-01-01T00:00:00Z` and `--end-time 2026-02-01T00:00:00Z`. The transport must forward `start_time` and `end_time` to the connector on every page. Choose smaller overlapping windows until each file fits within 32 MiB. Save each window in a separate directory and import each directory in turn. Repeated note IDs retain their history. Coverage reports the last window separately from previously retained notes.
