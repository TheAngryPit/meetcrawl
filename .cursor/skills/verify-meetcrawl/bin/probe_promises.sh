#!/usr/bin/env bash
# Usage: probe_promises.sh <scratch-dir>
# Checks ISA criteria ISC-1, ISC-2 and ISC-5 on the built binary.
set -euo pipefail

REPO_ROOT="${REPO_ROOT:-$(git rev-parse --show-toplevel)}"
scratch="${1:?usage: probe_promises.sh <scratch-dir>}"
mkdir -p "$scratch"
fail=0

log() { echo "[probe] $*"; }
bad() { echo "[probe] FAIL: $*"; fail=1; }
mode() { stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"; }

bin="$scratch/meetcrawl"
(cd "$REPO_ROOT" && GOWORK=off go build -o "$bin" ./cmd/meetcrawl)

src="$scratch/source"
mkdir -p "$src"
cp "$REPO_ROOT/testdata/fixtures/openwhispr/supported/transcriptions.db" "$src/"
sqlite3 "$src/transcriptions.db" 'pragma journal_mode=wal;' >/dev/null
before="$(cd "$src" && ls -l && sha256sum ./*)"
chmod 0444 "$src"/*
chmod 0555 "$src"

run_layout() {
  local name="$1" home="$scratch/home-$1"
  shift
  mkdir -p "$home"
  log "layout=$name"
  run() { env -u XDG_CONFIG_HOME -u XDG_DATA_HOME -u XDG_CACHE_HOME HOME="$home" "$@"; }
  run "$@" "$bin" init >/dev/null
  local i
  for i in 1 2; do
    run "$@" "$bin" --json sync --source openwhispr --source-db "$src/transcriptions.db" >"$scratch/sync-$name-$i.json" ||
      bad "$name: sync $i exited non-zero"
    grep -q '"artifacts": 3' "$scratch/sync-$name-$i.json" || bad "$name: sync $i did not report 3 artifacts"
  done
  run "$@" "$bin" index >/dev/null 2>&1 || bad "$name: index exited non-zero"

  local left
  left="$(find "$home" -path '*source-snapshots*' -type f)"
  [[ -z "$left" ]] || bad "$name: snapshot left behind: $left"

  local p m owned=0
  while IFS= read -r p; do
    [[ "${p#"$home"}" == *crawl* ]] || continue
    owned=$((owned + 1))
    m="$(mode "$p")"
    if [[ -d "$p" && "$m" != 700 ]]; then bad "$name: dir $m ${p#"$home"}"; fi
    if [[ -f "$p" && "$m" != 600 ]]; then bad "$name: file $m ${p#"$home"}"; fi
  done < <(find "$home" -mindepth 1)
  [[ "$owned" -gt 0 ]] || bad "$name: found no meetcrawl paths to check"
  log "$name: checked $owned paths"
}

run_layout xdg XDG_CONFIG_HOME="$scratch/home-xdg/.config" XDG_DATA_HOME="$scratch/home-xdg/.local/share" XDG_CACHE_HOME="$scratch/home-xdg/.cache"
if [[ "$(uname)" == Darwin ]]; then
  run_layout default
fi

chmod 0755 "$src"
chmod 0644 "$src"/*
after="$(cd "$src" && ls -l && sha256sum ./*)"
[[ "$before" == "$after" ]] || bad "source directory changed: $(diff <(echo "$before") <(echo "$after"))"

if [[ "$fail" -ne 0 ]]; then
  log "promises FAILED"
  exit 1
fi
log "promises ok"
