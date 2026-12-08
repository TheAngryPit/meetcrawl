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

rm -rf "$SCRATCH"
mkdir -p "$SCRATCH"
if [[ -z "$BIN" ]]; then
  BIN="$SCRATCH/meetcrawl"
  (cd "$REPO_ROOT" && go build -o "$BIN" ./cmd/meetcrawl)
fi
echo "[privacy] binary $BIN $("$BIN" --version | tr '\n' ' ')"

run() { env -i HOME="$HOME_DIR" PATH="$PATH" "$BIN" "$@"; }

new_home() {
  HOME_DIR="$SCRATCH/$1"
  mkdir -p "$HOME_DIR"
  run init >/dev/null
  run sync --source export-file --fixture "$FIXTURE" >/dev/null
  CFG="$(find "$HOME_DIR" -path '*meetcrawl/config.toml')"
  [[ -f "$CFG" ]] || fail "$1: no config.toml"
  cp "$CFG" "$SCRATCH/$1.default.toml"
}

configure() {
  sed "$2" "$SCRATCH/$1.default.toml" >"$CFG"
  if cmp -s "$CFG" "$SCRATCH/$1.default.toml"; then fail "$1: config edit did not apply"; fi
}

rule() { printf 's/rules = \\[\\]/rules = [{%s}]/' "$1"; }

index_db() { find "$HOME_DIR" -path '*meetcrawl/meetcrawl.db'; }

classes() { sqlite3 "$(index_db)" "select privacy_class || ':' || count(*) from meetings group by privacy_class;"; }

mcp_visible() {
  {
    printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"0"}}}'
    printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
    printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_meetings","arguments":{}}}'
    sleep 2
  } | run mcp >"$HOME_DIR/mcp.out"
  grep -q '"id":2' "$HOME_DIR/mcp.out" || fail "no list_meetings reply"
  { grep -o '\\\?"meeting_id\\\?":' "$HOME_DIR/mcp.out" || true; } | wc -l | tr -d ' '
}

expect_index() {
  local name="$1" want_class="$2" want_visible="$3" got visible
  run index >/dev/null 2>&1 || fail "$name: index failed"
  got="$(classes)"
  [[ "$got" == "$want_class" ]] || fail "$name: classes=$got want $want_class"
  visible="$(mcp_visible)"
  if [[ "$want_visible" == none ]]; then
    [[ "$visible" == 0 ]] || fail "$name: MCP lists $visible meetings, want none"
  else
    [[ "$visible" != 0 ]] || fail "$name: MCP lists none"
  fi
  echo "[privacy] ok $name: $got, mcp ids=$visible"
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
[[ "$(mcp_visible)" != 0 ]] || fail "stale: old index is no longer served"
configure stale "$(rule 'source = "export-file", class = "restricted"')"
expect_index stale-fixed restricted:4 none

echo "[privacy] privacy rules ok"
