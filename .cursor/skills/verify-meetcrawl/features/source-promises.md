# Source promises

The promises the README makes to a user about their data: meetcrawl never writes to a source, leaves no copy of a live source behind, and keeps its files private. These are ISA criteria ISC-1, ISC-2 and ISC-5.

## Sub-features

- `read-only-source`: two syncs against an OpenWhispr database in WAL mode, inside a `chmod 0555` directory, succeed and leave every source file byte-identical.
- `snapshot-removed`: no file stays under `source-snapshots/` after a sync.
- `private-modes`: every path meetcrawl creates (its config, data and cache directories and everything inside) is 0700 for directories and 0600 for files, on the XDG layout and, on macOS, the default layout.

## How to get to it (user POV)

- `meetcrawl init`, then `meetcrawl sync --source openwhispr --source-db <path>` twice, then `meetcrawl index`.

## Driving it with meetcrawl-verify

- Run `meetcrawl-verify doctor`, then `.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify drive --feature source-promises` with the same `RUN_ID`.
- Pass: exit 0 and `drive-<feature-id>.log` ends with `[probe] promises ok` and `drive ok feature=source-promises`. Each layout logs how many paths it checked.
- Fail: each problem is a `[probe] FAIL:` line naming the layout and the path, for example `xdg: dir 755 /.config/meetcrawl`.

## Gotchas

- The probe needs `sqlite3` to switch the fixture to WAL mode.
- It checks only paths whose name contains `crawl`. Parent directories such as `~/.config` belong to the user and keep their own mode.
- The default macOS layout runs only on macOS. Linux CI covers the XDG layout.
- The drive sets `MEETCRAWL_CONFIG=/dev/null`. Both layouts must ignore it and use their own temporary homes.
