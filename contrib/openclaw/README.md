# OpenClaw meeting exports

MeetCrawl reads a directory of already exported OpenClaw meeting sessions. Choose
an explicit export root containing `YYYY-MM-DD/<session>/metadata.json` and
`transcript.jsonl`. A session with a summary must also contain both `summary.json`
and `summary.md`. MeetCrawl preserves those files byte-for-byte in an encoded JSON
bundle and indexes their readable text locally.

The installed OpenClaw CLI can materialize a session with `openclaw transcripts
path <selector> --dir`. That command writes exports inside OpenClaw's own state
directory. Perform it separately, then provide an explicit export root to
MeetCrawl. MeetCrawl never invokes that command. OpenClaw may leave an older
`summary.json` on disk when it reports that the stored JSON is unreadable. A
pre-existing export does not prove that the current OpenClaw archive was exported
completely. Review any OpenClaw warnings before importing.

Sessions with an empty transcript and no summary count as skipped. An import needs at least one readable session.
