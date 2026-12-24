# Google Meet / Gemini (`gmeet` adapter)

Configure the gmeet source through the unified **`meetcrawl`** config at the config path printed by `meetcrawl init` (`~/.config/meetcrawl/config.toml` on Linux, `~/Library/Application Support/meetcrawl/config.toml` on macOS). Legacy standalone `gmeetcrawl` configs are not imported automatically.

## Archive path

The gmeet SQLite archive path is the top-level key **`gmeetcrawl_db`** (default under `~/.local/share/gmeetcrawl/` on Linux, `~/Library/Application Support/gmeetcrawl/` on macOS). Per-source settings live under **`[gmeet]`**.

## Meet folder roots

`meet_folder_roots` is a list of Drive folder ids or paths. Sync lists Gemini Docs only under these roots. The default is a single entry:

```toml
[gmeet]
meet_folder_roots = ["Google Meet"]
```

You can add more than one root:

```toml
[gmeet]
meet_folder_roots = ["Google Meet", "1AbCdEfGhIjKlMnOpQrStUvWxYz"]
```

Path entries are resolved under My Drive (`Google Meet`, `Archive/Meet`, and so on). Id entries are used directly.

The folder list is a scope filter. Ingest still requires a Gemini title match and a recognized export shape. A Doc may live directly under the root folder or inside a per-meeting subfolder.

## OAuth paths

For separate Google logins on the same machine, set `MEETCRAWL_GOOGLE_PROFILE`
to a distinct name for each account before running `auth`. Use the same name
for every command in that account's session or scheduled job. Use a separate
HOME for each archive and configure only that account's Drive folder IDs.
The profile selects a login. It does not isolate database paths or check
which account you choose in the browser.

Names accept 1 to 48 lowercase ASCII letters, digits or hyphens. An explicitly
empty name is invalid. Named profiles require the OS keychain and never read,
write or remove the default token file. Unset the variable to use the original
login described below.

Under `[gmeet]`, `oauth_client_path` and `token_path` point at the desktop OAuth client JSON and the token store. The defaults are `~/.config/gmeetcrawl/oauth-client.json` and `~/.config/gmeetcrawl/token.json`, on Linux and on macOS. Put the client file at `oauth_client_path`, or let `meetcrawl auth --client <path>` copy it there. Run **`meetcrawl auth`** (optional `--client <path>`, `--manual`). Scopes stay read-only: `drive.readonly` and `calendar.events.readonly`.

MeetCrawl checks the OS keychain first. If a failed write leaves a readable login there, `meetcrawl auth` stops before writing a fallback file. If the keychain is unavailable, the configured token file can still be used.

If the keychain later becomes readable and the token file also exists, MeetCrawl stops instead of guessing which account to use. It also stops if it cannot check the file path. Check the configured paths and permissions, restore keychain write access and run `meetcrawl auth` with the intended account. A successful keychain login removes the fallback file. Do not share either token.

At **`meetcrawl index`**, Calendar uses each path from `[gmeet]` unless `[calendar]` overrides it. Older configs can contain a second copy of both paths under `[calendar]`. Remove those two entries if you want Calendar to follow changes to `[gmeet]`.

Calendar can use a login held only in the OS keychain. If no login exists, indexing continues with the source's own event hints. A Calendar error prints a warning and leaves the rest of the index build running.

## Cache and logs

`[gmeet]` also carries `cache_dir` and `log_dir` (crawlkit-style paths, expanded from `~` on load).
