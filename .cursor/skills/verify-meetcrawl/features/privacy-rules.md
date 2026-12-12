# Privacy rules

A user decides which meetings an agent may read. `restricted` meetings are hidden from `meetcrawl mcp`. A setting meetcrawl cannot honour makes `meetcrawl index` fail instead of being ignored.

## Sub-features

- `default-private`: with no rule, meetings are `private` and MCP lists them.
- `shareable`: a `shareable` rule yields `shareable` meetings, visible to MCP.
- `restricted-hidden`: a `restricted` rule yields `restricted` meetings and `list_meetings`, `search_meetings` and `get_meeting` return none of them.
- `offset`: OpenWhispr and Grain start a minute apart with the same calendar UID. Indexing without Calendar keeps both recording times on one meeting. A restriction on Grain hides the meeting from all three tools.
- `title-regex-refused`: a rule with `title_regex` fails the index and writes no database.
- `export-class-refused`: `[export_file] privacy_class` other than `private` fails the index and writes no database.
- `old-index-served`: after a refused index, MCP still serves the previous index until an index succeeds.

## How to get to it (user POV)

- `meetcrawl init`, `meetcrawl sync --source export-file`, edit `config.toml`, `meetcrawl index`, then an agent calls `list_meetings` over `meetcrawl mcp`.

## Driving it with meetcrawl-verify

- Run `meetcrawl-verify doctor`, then `.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify drive --feature privacy-rules` with the same `RUN_ID`.
- Pass: exit 0 and `drive-<feature-id>.log` ends with `[privacy] privacy rules ok` and `drive ok feature=privacy-rules`.
- Set `MEETCRAWL_BIN=<path>` to drive a downloaded release instead of a build of the checkout. The first log line names the binary and its version.

## Gotchas

- `shareable` and `private` look the same through MCP. Read the class from the index database.
- The single-source cases use export-file. The mixed-source case shifts the start in a scratch copy of the Grain fixture.
- Each run uses a fresh subdirectory under the scratch path. The probe waits up to 30 seconds for each MCP initialization and tool reply.
- To check a slow start, set `MEETCRAWL_BIN` to a wrapper that waits three seconds before starting the binary for `mcp` and passes all other commands through. The same visibility assertions must pass.
- `[mcp] restricted_allowlist` is not driven here.
- `calendar_ical` rules are covered by `scripts/proof.sh`, not by this drive.
