#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="${REPO_ROOT:?}"
SCRATCH="${1:?usage: probe_privacy.sh <scratch-dir>}"
FIXTURE="$REPO_ROOT/testdata/fixtures/export-file/supported"
BIN="${MEETCRAWL_BIN:-}"

fail() {
  echo "[privacy] FAIL: $*"
  exit 1
}

mkdir -p "$SCRATCH"
SCRATCH="$(mktemp -d "$SCRATCH/run.XXXXXX")"
if [[ -z "$BIN" ]]; then
  BIN="$SCRATCH/meetcrawl"
  (cd "$REPO_ROOT" && go build -o "$BIN" ./cmd/meetcrawl)
fi
echo "[privacy] binary $BIN $("$BIN" --version | tr '\n' ' ')"

run() { env -i HOME="$HOME_DIR" PATH="$PATH" "$BIN" "$@"; }

init_home() {
  HOME_DIR="$SCRATCH/$1"
  mkdir -p "$HOME_DIR"
  mkfifo "$HOME_DIR/requests" "$HOME_DIR/responses"
  run init >/dev/null
  CFG="$(find "$HOME_DIR" -path '*meetcrawl/config.toml')"
  [[ -f "$CFG" ]] || fail "$1: no config.toml"
  cp "$CFG" "$SCRATCH/$1.default.toml"
}

new_home() {
  init_home "$1"
  run sync --source export-file --fixture "$FIXTURE" >/dev/null
}

configure() {
  sed "$2" "$SCRATCH/$1.default.toml" >"$CFG"
  if cmp -s "$CFG" "$SCRATCH/$1.default.toml"; then fail "$1: config edit did not apply"; fi
}

rule() { printf 's/rules = \\[\\]/rules = [{%s}]/' "$1"; }

index_db() { find "$HOME_DIR" -path '*meetcrawl/meetcrawl.db'; }

classes() { sqlite3 "$(index_db)" "select privacy_class || ':' || count(*) from meetings group by privacy_class order by privacy_class;"; }

mcp_call() {
  local tool="$1" args="$2" reply pid
  run mcp <"$HOME_DIR/requests" >"$HOME_DIR/responses" &
  pid=$!
  {
    printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"0"}}}' >&3
    IFS= read -r -t 30 reply <&4 || fail "$tool: no initialize reply"
    [[ "$reply" == *'"id":1'* && "$reply" == *'"result":'* ]] || fail "$tool: initialize failed"
    printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}' >&3
    printf '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"%s","arguments":%s}}\n' "$tool" "$args" >&3
    IFS= read -r -t 30 reply <&4 || fail "$tool: no tool reply"
    [[ "$reply" == *'"id":2'* && "$reply" == *'"result":'* ]] || fail "$tool: invalid tool reply"
    printf '%s\n' "$reply" >"$HOME_DIR/mcp.out"
  } 3>"$HOME_DIR/requests" 4<"$HOME_DIR/responses"
  wait "$pid" || fail "$tool: mcp exited non-zero"
}

count_in_reply() { { grep -o "$1" "$HOME_DIR/mcp.out" || true; } | wc -l | tr -d ' '; }

mcp_read() {
  local id
  id="$(sqlite3 "$(index_db)" "select meeting_id from meetings order by meeting_id limit 1;")"
  [[ -n "$id" ]] || fail "index has no meeting"
  mcp_call list_meetings '{}'
  LISTED="$(count_in_reply '\\\?"meeting_id\\\?":')"
  mcp_call search_meetings '{"query":"standup"}'
  SEARCHED="$(count_in_reply '\\\?"meeting_id\\\?":')"
  mcp_call get_meeting "{\"meeting_id\":\"$id\"}"
  FETCHED="$(count_in_reply 'Synthetic standup transcript')"
}

expect_index() {
  local name="$1" want_class="$2" want_visible="$3" got
  run index >/dev/null 2>&1 || fail "$name: index failed"
  got="$(classes)"
  [[ "$got" == "$want_class" ]] || fail "$name: classes=$got want $want_class"
  mcp_read
  local seen="list=$LISTED search=$SEARCHED get=$FETCHED"
  if [[ "$want_visible" == none ]]; then
    [[ "$LISTED$SEARCHED$FETCHED" == 000 ]] || fail "$name: MCP leaks restricted meetings, $seen"
  else
    [[ "$LISTED" != 0 && "$SEARCHED" != 0 && "$FETCHED" != 0 ]] || fail "$name: MCP hides meetings, $seen"
  fi
  echo "[privacy] ok $name: $got, $seen"
}

expect_refused() {
  local name="$1" reason="$2" out
  if out="$(run index 2>&1)"; then fail "$name: index accepted the config"; fi
  [[ "$out" == *"$reason"* ]] || fail "$name: reason missing, got: $out"
  echo "[privacy] ok $name: $out"
}

new_home default
expect_index default private:4 some

new_home shareable
configure shareable "$(rule 'source = "export-file", class = "shareable"')"
expect_index shareable shareable:4 some

new_home restricted
configure restricted "$(rule 'source = "export-file", class = "restricted"')"
expect_index restricted restricted:4 none

init_home offset
configure offset "$(rule 'source = "grain", class = "restricted"')"
grain="$SCRATCH/grain"
cp -R "$REPO_ROOT/testdata/fixtures/grain/supported" "$grain"
sed 's/T14:00:00Z/T14:01:00Z/' "$REPO_ROOT/testdata/fixtures/grain/supported/manifest.json" >"$grain/manifest.json"
run sync --source openwhispr --source-db "$REPO_ROOT/testdata/fixtures/openwhispr/supported/transcriptions.db" >/dev/null
run sync --source grain --fixture "$grain" >/dev/null
expect_index offset restricted:1 none
starts="$(sqlite3 "$(index_db)" 'select count(distinct window_start) from content_sources;')"
[[ "$starts" == 2 ]] || fail "offset: expected two distinct recording starts"

init_home weekly
configure weekly "$(rule 'source = "grain", class = "restricted"')"
sed 's/2026-01-15/2026-01-22/g' "$REPO_ROOT/testdata/fixtures/grain/supported/manifest.json" >"$grain/manifest.json"
run sync --source openwhispr --source-db "$REPO_ROOT/testdata/fixtures/openwhispr/supported/transcriptions.db" >/dev/null
run sync --source grain --fixture "$grain" >/dev/null
run index --calendar-fixture "$REPO_ROOT/testdata/fixtures/calendar/synthetic" >/dev/null 2>&1 || fail "weekly: index failed"
[[ "$(classes)" == $'private:1\nrestricted:1' ]] || fail "weekly: partial calendar joined separate weeks"
echo "[privacy] ok weekly: separate private and restricted occurrences"

new_home title-regex
configure title-regex "$(rule 'title_regex = "x", class = "restricted"')"
expect_refused title-regex "title_regex is not supported"
[[ -z "$(index_db)" ]] || fail "title-regex: wrote an index"

new_home export-class
configure export-class "s/^privacy_class = 'private'/privacy_class = 'restricted'/"
expect_refused export-class "privacy_class is not supported"
[[ -z "$(index_db)" ]] || fail "export-class: wrote an index"

new_home stale
expect_index stale-before private:4 some
configure stale "$(rule 'title_regex = "x", class = "restricted"')"
expect_refused stale-refused "title_regex is not supported"
mcp_read
[[ "$LISTED" != 0 && "$SEARCHED" != 0 && "$FETCHED" != 0 ]] || fail "stale: old index is no longer served"
configure stale "$(rule 'source = "export-file", class = "restricted"')"
expect_index stale-fixed restricted:4 none

echo "[privacy] privacy rules ok"
