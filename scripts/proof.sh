#!/usr/bin/env bash
# Phase 1 headless proof (docs/SPEC.md section 9). Synthetic fixtures only.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PROOF_DIR="${REPO_ROOT}/proof"
BUILD_HOME="${HOME}"
PROOF_HOME="$(mktemp -d)"
export HOME="${PROOF_HOME}"
export GOMODCACHE="${BUILD_HOME}/go/pkg/mod"
export GOPATH="${BUILD_HOME}/go"

# crawlkit resolves config/data dirs per OS (XDG on Linux, Application Support on macOS).
unset MEETCRAWL_CONFIG XDG_CONFIG_HOME XDG_DATA_HOME XDG_CACHE_HOME XDG_STATE_HOME
case "$(uname -s)" in
  Darwin) CONFIG_ROOT_REL="Library/Application Support"; DATA_ROOT_REL="Library/Application Support" ;;
  *) CONFIG_ROOT_REL=".config"; DATA_ROOT_REL=".local/share" ;;
esac

# data_root <home>: base directory that holds <app>/<app>.db archives.
data_root() { printf '%s/%s' "$1" "${DATA_ROOT_REL}"; }

MEETCRAWL_CFG="${HOME}/${CONFIG_ROOT_REL}/meetcrawl/config.toml"
INDEX_DB="$(data_root "${HOME}")/meetcrawl/meetcrawl.db"
READS_DB="$(data_root "${HOME}")/meetcrawl/reads.db"

WHISP_SUPPORTED_DB="${REPO_ROOT}/testdata/fixtures/openwhispr/supported/transcriptions.db"
WHISP_UNSUPPORTED_DB="${REPO_ROOT}/testdata/fixtures/openwhispr/unsupported/transcriptions.db"
GMEET_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/gdrive/supported"
GMEET_UNSUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/gdrive/unsupported"
EXPORT_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/export-file/supported"
EXPORT_UNSUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/export-file/unsupported"
GRAIN_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/grain/supported"
GRANOLA_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/granola/supported"
FIREFLIES_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/fireflies/supported"
FATHOM_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/fathom/supported"
KRISP_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/krisp/supported"
CIRCLEBACK_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/circleback/supported"
TLDV_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/tldv/supported"
POCKET_SUPPORTED_FIX="${REPO_ROOT}/testdata/fixtures/pocket/supported"
CALENDAR_FIX="${REPO_ROOT}/testdata/fixtures/calendar/synthetic"

mkdir -p "${PROOF_DIR}"
BINDIR="${PROOF_HOME}/bin"
mkdir -p "${BINDIR}"

log() {
  echo "[proof] $*" | tee -a "${PROOF_DIR}/proof.log"
}

fail() {
  log "FAIL: $*"
  exit 1
}

json_get() {
  local path="$1"
  local json="$2"
  PATH_VAL="${path}" JSON_DOC="${json}" python3 <<'PY'
import json, os
doc = json.loads(os.environ["JSON_DOC"])
cur = doc
for key in os.environ["PATH_VAL"].split("."):
    cur = cur[key]
print(cur)
PY
}

fixture_sha256_file="${PROOF_DIR}/fixtures.sha256"
record_fixture_hashes() {
  local sha=(sha256sum)
  command -v sha256sum >/dev/null 2>&1 || sha=(shasum -a 256)
  find "${REPO_ROOT}/testdata/fixtures" -type f ! -name '.gitkeep' -print0 | sort -z | xargs -0 "${sha[@]}" >"$1"
}

assert_fixture_hashes_unchanged() {
  local before="$1" after="$2"
  if ! diff -q "$before" "$after" >/dev/null; then
    diff -u "$before" "$after" | tee -a "${PROOF_DIR}/fixtures-diff.log" || true
    fail "fixture sha256 changed after sync/index"
  fi
  log "fixture sha256 unchanged"
}

build_binaries() {
  log "building meetcrawl binary"
  (
    cd "${REPO_ROOT}"
    HOME="${BUILD_HOME}" GOWORK=off go build -o "${BINDIR}/meetcrawl" ./cmd/meetcrawl
  ) >>"${PROOF_DIR}/build.log" 2>&1
}

run_doctor_after_init() {
  log "check: doctor after init"
  "${BINDIR}/meetcrawl" --json doctor >>"${PROOF_DIR}/doctor.log" 2>&1
  log "doctor ok"
}

run_before_index() {
  local out
  out="$("${BINDIR}/meetcrawl" --json status)"
  [[ "$(json_get result.meetings "${out}")" == 0 ]] || fail "expected zero meetings before indexing"
  if out="$("${BINDIR}/meetcrawl" --json search standup 2>>"${PROOF_DIR}/before-index.log")"; then
    fail "search succeeded before indexing"
  fi
  echo "${out}" >>"${PROOF_DIR}/before-index.log"
  [[ -n "${out}" && "$(json_get error "${out}")" == *"meetcrawl index"* ]] || fail "search omitted the indexing hint from JSON"
  [[ ! -e "${INDEX_DB}" ]] || fail "status or search created the index"
  log "status and search before indexing ok"
}

run_auth_no_network() {
  log "check: auth fails closed without oauth client (no network)"
  local auth_code=0 auth_out
  set +e
  auth_out="$("${BINDIR}/meetcrawl" --json auth 2>&1)"
  auth_code=$?
  set -e
  echo "${auth_out}" >>"${PROOF_DIR}/auth.log"
  [[ "${auth_code}" -ne 0 ]] || fail "meetcrawl auth exited 0 without oauth client"
  printf '%s' "${auth_out}" | grep -qi 'oauth' || fail "auth missing oauth client hint"
  log "auth fail-closed ok"
}

run_registry_synthetic_test() {
  log "check: registry synthetic adapter index + MCP"
  (
    cd "${REPO_ROOT}"
    HOME="${BUILD_HOME}" GOWORK=off go test ./internal/adapters/registry/ -run TestSyntheticAdapterIndexAndMCP -count=1
  ) >>"${PROOF_DIR}/registry-synthetic.log" 2>&1
  log "registry synthetic test ok"
}

run_sync_ingest() {
  log "check 1: meetcrawl sync ingest counts"
  "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/meet-init.log" 2>&1
  run_doctor_after_init
  run_before_index
  run_auth_no_network
  local whisp_out
  whisp_out="$("${BINDIR}/meetcrawl" --json sync --source openwhispr --source-db "${WHISP_SUPPORTED_DB}" 2>>"${PROOF_DIR}/whisp-sync.log")"
  echo "${whisp_out}" >>"${PROOF_DIR}/whisp-sync.log"
  local whisp_artifacts
  whisp_artifacts="$(json_get result.artifacts "${whisp_out}")"
  [[ "${whisp_artifacts}" == "3" ]] || fail "openwhispr artifacts=${whisp_artifacts} want 3"

  local gmeet_out
  gmeet_out="$("${BINDIR}/meetcrawl" --json sync --source gmeet --fixture "${GMEET_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/gmeet-sync.log")"
  echo "${gmeet_out}" >>"${PROOF_DIR}/gmeet-sync.log"
  local gmeet_artifacts
  gmeet_artifacts="$(json_get result.artifacts "${gmeet_out}")"
  [[ "${gmeet_artifacts}" == "3" ]] || fail "gmeet artifacts=${gmeet_artifacts} want 3"

  local export_out
  export_out="$("${BINDIR}/meetcrawl" --json sync --source export-file --fixture "${EXPORT_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/export-sync.log")"
  echo "${export_out}" >>"${PROOF_DIR}/export-sync.log"
  local export_artifacts
  export_artifacts="$(json_get result.artifacts "${export_out}")"
  [[ "${export_artifacts}" == "4" ]] || fail "export-file artifacts=${export_artifacts} want 4"

  local grain_out
  grain_out="$("${BINDIR}/meetcrawl" --json sync --source grain --fixture "${GRAIN_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/grain-sync.log")"
  echo "${grain_out}" >>"${PROOF_DIR}/grain-sync.log"
  local grain_artifacts
  grain_artifacts="$(json_get result.artifacts "${grain_out}")"
  [[ "${grain_artifacts}" == "1" ]] || fail "grain artifacts=${grain_artifacts} want 1"

  local granola_out
  granola_out="$("${BINDIR}/meetcrawl" --json sync --source granola --fixture "${GRANOLA_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/granola-sync.log")"
  echo "${granola_out}" >>"${PROOF_DIR}/granola-sync.log"
  local granola_artifacts
  granola_artifacts="$(json_get result.artifacts "${granola_out}")"
  [[ "${granola_artifacts}" == "1" ]] || fail "granola artifacts=${granola_artifacts} want 1"

  local fireflies_out
  fireflies_out="$("${BINDIR}/meetcrawl" --json sync --source fireflies --fixture "${FIREFLIES_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/fireflies-sync.log")"
  echo "${fireflies_out}" >>"${PROOF_DIR}/fireflies-sync.log"
  local fireflies_artifacts
  fireflies_artifacts="$(json_get result.artifacts "${fireflies_out}")"
  [[ "${fireflies_artifacts}" == "1" ]] || fail "fireflies artifacts=${fireflies_artifacts} want 1"

  local fathom_out
  fathom_out="$("${BINDIR}/meetcrawl" --json sync --source fathom --fixture "${FATHOM_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/fathom-sync.log")"
  echo "${fathom_out}" >>"${PROOF_DIR}/fathom-sync.log"
  local fathom_artifacts
  fathom_artifacts="$(json_get result.artifacts "${fathom_out}")"
  [[ "${fathom_artifacts}" == "1" ]] || fail "fathom artifacts=${fathom_artifacts} want 1"

  local krisp_out
  krisp_out="$("${BINDIR}/meetcrawl" --json sync --source krisp --fixture "${KRISP_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/krisp-sync.log")"
  echo "${krisp_out}" >>"${PROOF_DIR}/krisp-sync.log"
  local krisp_artifacts
  krisp_artifacts="$(json_get result.artifacts "${krisp_out}")"
  [[ "${krisp_artifacts}" == "1" ]] || fail "krisp artifacts=${krisp_artifacts} want 1"

  local circleback_out
  circleback_out="$("${BINDIR}/meetcrawl" --json sync --source circleback --fixture "${CIRCLEBACK_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/circleback-sync.log")"
  echo "${circleback_out}" >>"${PROOF_DIR}/circleback-sync.log"
  local circleback_artifacts
  circleback_artifacts="$(json_get result.artifacts "${circleback_out}")"
  [[ "${circleback_artifacts}" == "1" ]] || fail "circleback artifacts=${circleback_artifacts} want 1"

  local tldv_out
  tldv_out="$("${BINDIR}/meetcrawl" --json sync --source tldv --fixture "${TLDV_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/tldv-sync.log")"
  echo "${tldv_out}" >>"${PROOF_DIR}/tldv-sync.log"
  local tldv_artifacts
  tldv_artifacts="$(json_get result.artifacts "${tldv_out}")"
  [[ "${tldv_artifacts}" == "1" ]] || fail "tldv artifacts=${tldv_artifacts} want 1"

  local pocket_out
  pocket_out="$("${BINDIR}/meetcrawl" --json sync --source pocket --fixture "${POCKET_SUPPORTED_FIX}" 2>>"${PROOF_DIR}/pocket-sync.log")"
  echo "${pocket_out}" >>"${PROOF_DIR}/pocket-sync.log"
  local pocket_artifacts
  pocket_artifacts="$(json_get result.artifacts "${pocket_out}")"
  [[ "${pocket_artifacts}" == "1" ]] || fail "pocket artifacts=${pocket_artifacts} want 1"
  log "sync ingest ok (3 + 3 + 4 + 1 + 1 + 1 + 1 + 1 + 1 + 1 + 1 artifacts)"
}

patch_meetcrawl_privacy() {
  [[ -f "${MEETCRAWL_CFG}" ]] || fail "meetcrawl config missing at ${MEETCRAWL_CFG}"
  python3 <<PY
from pathlib import Path
p = Path("${MEETCRAWL_CFG}")
text = p.read_text()
block = '''[[privacy.rules]]
calendar_ical = "cal-synthetic-001"
class = "restricted"
'''
if "calendar_ical = \"cal-synthetic-001\"" not in text:
    text = text.replace("rules = []", block.strip())
    p.write_text(text)
PY
}

run_index_checks() {
  log "check 2-3: index dedup, adhoc, pt-PT search"
  patch_meetcrawl_privacy
  local idx_out
  idx_out="$("${BINDIR}/meetcrawl" --json index --calendar-fixture "${CALENDAR_FIX}" 2>>"${PROOF_DIR}/index.log")"
  echo "${idx_out}" >>"${PROOF_DIR}/index.log"
  local meetings
  meetings="$(json_get result.meetings "${idx_out}")"
  [[ "${meetings}" == "7" ]] || fail "index meetings=${meetings} want 7"
  [[ -f "${INDEX_DB}" ]] || fail "index db missing at ${INDEX_DB}"

  local dedup_fidelity adhoc_count
  dedup_fidelity="$(sqlite3 "${INDEX_DB}" "select best_fidelity from meetings where meeting_id not like 'adhoc:%' limit 1;")"
  [[ "${dedup_fidelity}" == "transcript" ]] || fail "dedup best_fidelity=${dedup_fidelity} want transcript"
  adhoc_count="$(sqlite3 "${INDEX_DB}" "select count(*) from meetings where meeting_id like 'adhoc:%';")"
  [[ "${adhoc_count}" == "5" ]] || fail "adhoc meetings=${adhoc_count} want 5"

  local enriched_ical shared_meeting_id adhoc_mid whisp_on_shared gmeet_on_shared other_meeting_for_transcript
  enriched_ical="$(sqlite3 "${INDEX_DB}" "select ical_uid from meetings where ical_uid = 'cal-synthetic-001' limit 1;")"
  [[ "${enriched_ical}" == "cal-synthetic-001" ]] || fail "calendar enrichment missing ical_uid cal-synthetic-001"

  shared_meeting_id="$(ICAL='cal-synthetic-001' START='2026-01-15T14:00:00Z' python3 <<'PY'
import hashlib, os
payload = f"{os.environ['ICAL']}|{os.environ['START']}"
print(hashlib.sha256(payload.encode()).hexdigest())
PY
)"
  whisp_on_shared="$(sqlite3 "${INDEX_DB}" "
select count(*) from content_sources cs
join meeting_contents c on cs.meeting_id = c.meeting_id and cs.content_hash = c.content_hash
where cs.meeting_id = '${shared_meeting_id}' and cs.source = 'openwhispr'
  and c.normalized_text like '%Synthetic standup transcript%'
")"
  gmeet_on_shared="$(sqlite3 "${INDEX_DB}" "
select count(*) from content_sources cs
join meeting_contents c on cs.meeting_id = c.meeting_id and cs.content_hash = c.content_hash
where cs.meeting_id = '${shared_meeting_id}' and cs.source = 'gmeet-gemini'
  and c.normalized_text like '%Synthetic standup transcript%'
")"
  [[ "${whisp_on_shared}" -ge 1 && "${gmeet_on_shared}" -ge 1 ]] || fail "shared meeting_id=${shared_meeting_id} missing openwhispr (${whisp_on_shared}) or gmeet-gemini (${gmeet_on_shared}) on deduped transcript"
  other_meeting_for_transcript="$(sqlite3 "${INDEX_DB}" "
select count(distinct cs.meeting_id) from content_sources cs
join meeting_contents c on cs.meeting_id = c.meeting_id and cs.content_hash = c.content_hash
where cs.source in ('openwhispr','gmeet-gemini')
  and c.normalized_text like '%Synthetic standup transcript%'
  and cs.meeting_id != '${shared_meeting_id}'
")"
  [[ "${other_meeting_for_transcript}" == "0" ]] || fail "gmeet/openwhispr transcript artifacts split across meeting_ids (extra=${other_meeting_for_transcript})"

  adhoc_mid="$(sqlite3 "${INDEX_DB}" "select meeting_id from meetings where meeting_id like 'adhoc:%' limit 1;")"
  [[ -n "${adhoc_mid}" && "${adhoc_mid}" == adhoc:* ]] || fail "adhoc meeting_id=${adhoc_mid} want adhoc: prefix"
  log "shared meeting_id=${shared_meeting_id} (gmeet+openwhispr deduped)"
  log "adhoc meeting_id=${adhoc_mid}"
  log "calendar enrichment linked synthetic event"

  local search_out
  search_out="$("${BINDIR}/meetcrawl" --json search reuniao --limit=1 2>>"${PROOF_DIR}/search.log")"
  echo "${search_out}" >>"${PROOF_DIR}/search.log"
  SEARCH_JSON="${search_out}" python3 <<'PY' || fail "pt-PT search missed accented fixture text"
import json, os
doc = json.loads(os.environ["SEARCH_JSON"])
hits = doc.get("result", {}).get("hits") or doc.get("hits")
if not hits or len(hits) != 1:
    raise SystemExit(1)
snip = (hits[0].get("snippet") or "").lower()
if "reuni" not in snip:
    raise SystemExit(2)
PY
  local status_out
  status_out="$("${BINDIR}/meetcrawl" --json status 2>>"${PROOF_DIR}/status.log")"
  echo "${status_out}" >>"${PROOF_DIR}/status.log"
  local status_meetings
  status_meetings="$(json_get result.meetings "${status_out}")"
  [[ "${status_meetings}" == "7" ]] || fail "status meetings=${status_meetings} want 7"
  log "index dedup, pt-PT search, and status ok"
}

run_mcp_check() {
  log "check 4: MCP stdio session"
  export PROOF_MCP_CFG="${MEETCRAWL_CFG}"
  export PROOF_MCP_READS="${READS_DB}"
  export PROOF_MCP_BIN="${BINDIR}/meetcrawl"
  export PROOF_MCP_SHAREABLE_MEETING_ID
  PROOF_MCP_SHAREABLE_MEETING_ID="$(sqlite3 "${INDEX_DB}" "select meeting_id from meetings where meeting_id like 'adhoc:%' limit 1;")"
  [[ -n "${PROOF_MCP_SHAREABLE_MEETING_ID}" ]] || fail "MCP proof missing shareable adhoc meeting_id"
  (
    cd "${REPO_ROOT}"
    HOME="${BUILD_HOME}" GOWORK=off go run ./scripts/proof_mcp.go
  ) >>"${PROOF_DIR}/mcp.log" 2>&1
  log "MCP checks ok"
}

run_rebuild_hash() {
  log "check 5: rebuildable ordered-row-dump hash"
  local hash1 hash2
  hash1="$(
    cd "${REPO_ROOT}"
    HOME="${BUILD_HOME}" GOWORK=off go run ./scripts/proof_index_hash.go "${INDEX_DB}"
  )"
  rm -f "${INDEX_DB}"
  "${BINDIR}/meetcrawl" --json index --calendar-fixture "${CALENDAR_FIX}" >>"${PROOF_DIR}/reindex.log" 2>&1
  hash2="$(
    cd "${REPO_ROOT}"
    HOME="${BUILD_HOME}" GOWORK=off go run ./scripts/proof_index_hash.go "${INDEX_DB}"
  )"
  [[ "${hash1}" == "${hash2}" ]] || fail "reindex hash mismatch ${hash1} vs ${hash2}"
  log "rebuild hash stable: ${hash1}"
  echo "${hash1}" >"${PROOF_DIR}/index-dump.hash"
}

run_metadata_deps_check() {
  log "check 6: metadata control.v1 and no crawlkit/remote deps"
  local meta_out schema
  meta_out="$("${BINDIR}/meetcrawl" --json metadata 2>>"${PROOF_DIR}/metadata.log")"
  echo "${meta_out}" >>"${PROOF_DIR}/metadata.log"
  schema="$(json_get schema_version "${meta_out}")"
  [[ "${schema}" == "crawlkit.control.v1" ]] || fail "metadata schema_version=${schema} want crawlkit.control.v1"
  if (
    cd "${REPO_ROOT}"
    HOME="${BUILD_HOME}" GOWORK=off go list -deps ./...
  ) | grep -Fq 'github.com/openclaw/crawlkit/remote'; then
    fail "go list -deps contains crawlkit/remote"
  fi
  log "metadata control.v1 and deps ok (no crawlkit/remote)"
}

run_unsupported_schema() {
  log "check 7: unsupported_schema fail-closed"
  local iso_home whisp_db gmeet_db export_db

  iso_home="$(mktemp -d "${PROOF_HOME}/whisp.XXXXXX")"
  HOME="${iso_home}" "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/whisp-unsupported-init.log" 2>&1
  whisp_db="$(data_root "${iso_home}")/whispcrawl/whispcrawl.db"
  local whisp_code=0 whisp_out
  set +e
  whisp_out="$(HOME="${iso_home}" "${BINDIR}/meetcrawl" --json sync --source openwhispr --source-db "${WHISP_UNSUPPORTED_DB}" 2>&1)"
  whisp_code=$?
  set -e
  echo "${whisp_out}" >>"${PROOF_DIR}/whisp-unsupported.log"
  [[ "${whisp_code}" -ne 0 ]] || fail "openwhispr unsupported fixture exited 0"
  printf '%s' "${whisp_out}" | grep -q unsupported_schema || fail "openwhispr missing unsupported_schema"
  [[ ! -f "${whisp_db}" ]] || fail "openwhispr wrote archive on unsupported schema"

  iso_home="$(mktemp -d "${PROOF_HOME}/gmeet.XXXXXX")"
  HOME="${iso_home}" "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/gmeet-unsupported-init.log" 2>&1
  gmeet_db="$(data_root "${iso_home}")/gmeetcrawl/gmeetcrawl.db"
  local gmeet_code=0 gmeet_out
  set +e
  gmeet_out="$(HOME="${iso_home}" "${BINDIR}/meetcrawl" --json sync --source gmeet --fixture "${GMEET_UNSUPPORTED_FIX}" 2>&1)"
  gmeet_code=$?
  set -e
  echo "${gmeet_out}" >>"${PROOF_DIR}/gmeet-unsupported.log"
  [[ "${gmeet_code}" -ne 0 ]] || fail "gmeet unsupported fixture exited 0"
  printf '%s' "${gmeet_out}" | grep -q unsupported_schema || fail "gmeet missing unsupported_schema"
  [[ ! -f "${gmeet_db}" ]] || fail "gmeet wrote archive on unsupported schema"

  HOME="${iso_home}" "${BINDIR}/meetcrawl" sync --source gmeet \
    --fixture "${REPO_ROOT}/testdata/fixtures/gdrive/combined-markdown" >>"${PROOF_DIR}/gmeet-combined.log" 2>&1
  [[ "$(sqlite3 "${gmeet_db}" "select count(distinct fidelity) from artifacts where
    (fidelity='notes' and normalized_text like '%Synthetic summary%' and normalized_text not like '%Synthetic dialogue%')
    or (fidelity='transcript' and normalized_text like '%Synthetic dialogue%' and normalized_text not like '%Synthetic summary%');")" == 2 ]] \
    || fail "combined Gemini Markdown did not separate notes and transcript"

  iso_home="$(mktemp -d "${PROOF_HOME}/export.XXXXXX")"
  HOME="${iso_home}" "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/export-unsupported-init.log" 2>&1
  export_db="$(data_root "${iso_home}")/exportcrawl/exportcrawl.db"
  local export_code=0 export_out
  set +e
  export_out="$(HOME="${iso_home}" "${BINDIR}/meetcrawl" --json sync --source export-file --fixture "${EXPORT_UNSUPPORTED_FIX}" 2>&1)"
  export_code=$?
  set -e
  echo "${export_out}" >>"${PROOF_DIR}/export-unsupported.log"
  [[ "${export_code}" -ne 0 ]] || fail "export-file unsupported fixture exited 0"
  printf '%s' "${export_out}" | grep -q unsupported_schema || fail "export-file missing unsupported_schema"
  [[ ! -f "${export_db}" ]] || fail "export-file wrote archive on unsupported schema"
  log "unsupported_schema fail-closed ok"
}

run_rule_refused() {
  local name="$1" rule="$2" reason="$3" home cfg out
  log "refuse privacy rule: $name"
  home="$(mktemp -d "${PROOF_HOME}/rule.XXXXXX")"
  HOME="${home}" "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/$name.log" 2>&1
  HOME="${home}" "${BINDIR}/meetcrawl" sync --source export-file --fixture "${EXPORT_SUPPORTED_FIX}" >>"${PROOF_DIR}/$name.log" 2>&1
  cfg="${home}/${CONFIG_ROOT_REL}/meetcrawl/config.toml"
  sed "s/rules = \[\]/rules = [{$rule}]/" "${cfg}" >"${cfg}.new"
  mv "${cfg}.new" "${cfg}"
  grep -Fq "$rule" "${cfg}" || fail "$name rule not written to config"
  if out="$(HOME="${home}" "${BINDIR}/meetcrawl" index 2>&1)"; then
    fail "index accepted $name"
  fi
  echo "${out}" >>"${PROOF_DIR}/$name.log"
  [[ "$out" == *"$reason"* ]] || fail "$name refusal missing its reason: $out"
  [[ ! -f "$(data_root "${home}")/meetcrawl/meetcrawl.db" ]] || fail "index wrote a database with $name"
}

run_shareable_class() {
  log "a shareable privacy rule yields shareable meetings"
  local home cfg classes
  home="$(mktemp -d "${PROOF_HOME}/shareable.XXXXXX")"
  HOME="${home}" "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/shareable.log" 2>&1
  HOME="${home}" "${BINDIR}/meetcrawl" sync --source export-file --fixture "${EXPORT_SUPPORTED_FIX}" >>"${PROOF_DIR}/shareable.log" 2>&1
  cfg="${home}/${CONFIG_ROOT_REL}/meetcrawl/config.toml"
  sed 's/rules = \[\]/rules = [{source = "export-file", class = "shareable"}]/' "${cfg}" >"${cfg}.new"
  mv "${cfg}.new" "${cfg}"
  HOME="${home}" "${BINDIR}/meetcrawl" index >>"${PROOF_DIR}/shareable.log" 2>&1
  classes="$(sqlite3 "$(data_root "${home}")/meetcrawl/meetcrawl.db" "select group_concat(distinct privacy_class) from meetings;")"
  [[ "${classes}" == "shareable" ]] || fail "shareable rule gave privacy_class=${classes}"
}

run_export_privacy_class_refused() {
  log "export_file privacy_class is refused"
  local home cfg out code=0
  home="$(mktemp -d "${PROOF_HOME}/export-class.XXXXXX")"
  HOME="${home}" "${BINDIR}/meetcrawl" init >>"${PROOF_DIR}/export-class.log" 2>&1
  HOME="${home}" "${BINDIR}/meetcrawl" sync --source export-file --fixture "${EXPORT_SUPPORTED_FIX}" >>"${PROOF_DIR}/export-class.log" 2>&1
  cfg="${home}/${CONFIG_ROOT_REL}/meetcrawl/config.toml"
  sed "s/^privacy_class = 'private'/privacy_class = 'restricted'/" "${cfg}" >"${cfg}.new"
  mv "${cfg}.new" "${cfg}"
  grep -q "privacy_class = 'restricted'" "${cfg}" || fail "export_file privacy_class not written to config"
  set +e
  out="$(HOME="${home}" "${BINDIR}/meetcrawl" index 2>&1)"
  code=$?
  set -e
  echo "${out}" >>"${PROOF_DIR}/export-class.log"
  [[ "${code}" -ne 0 ]] || fail "index accepted export_file privacy_class=restricted"
  printf '%s' "${out}" | grep -q "privacy_class is not supported" || fail "export_file refusal missing its reason"
  [[ ! -f "$(data_root "${home}")/meetcrawl/meetcrawl.db" ]] || fail "index wrote a database despite export_file privacy_class"
}

write_summary() {
  python3 - <<PY
import json, pathlib
root = pathlib.Path("${PROOF_DIR}")
summary = {
    "ok": True,
    "home": "${PROOF_HOME}",
    "binary": "meetcrawl",
    "checks": [
        "sync_ingest",
        "index_dedup_adhoc",
        "pt_pt_search",
        "mcp_stdio_read_log",
        "fixture_sha256_unchanged",
        "index_rebuild_hash",
        "metadata_control_v1_no_remote_deps",
        "unsupported_schema_fail_closed",
        "title_regex_refused",
        "unknown_rule_class_refused",
        "unknown_source_kind_refused",
        "shareable_class",
        "export_privacy_class_refused",
        "doctor_after_init",
        "reads_before_index",
        "auth_fail_closed_no_oauth",
        "status_after_index",
        "registry_synthetic_index_mcp",
    ],
    "index_dump_hash": (root / "index-dump.hash").read_text().strip() if (root / "index-dump.hash").exists() else "",
    "metadata_check": "passed",
}
(root / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")
PY
  log "wrote ${PROOF_DIR}/summary.json"
}

cleanup() {
  rm -rf "${PROOF_HOME}"
}
trap cleanup EXIT

main() {
  log "proof start repo=${REPO_ROOT} home=${PROOF_HOME}"
  record_fixture_hashes "${fixture_sha256_file}.before"
  build_binaries
  run_sync_ingest
  python3 -B scripts/check_reconciliation.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_granola_pages.py
  python3 -B scripts/check_pagination.py
  python3 -B scripts/check_backfill.py
  python3 scripts/check_calendar_scope.py "${BINDIR}/meetcrawl"
  python3 scripts/check_rescheduled.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_backup_continuity.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_schedule.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_granola_mcp.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_note_exports.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_state_integrity.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_transcript_inventory.py "${BINDIR}/meetcrawl"
  python3 -B contrib/chatgpt-meetings/test_export.py
  python3 -B scripts/check_recovery.py "${BINDIR}/meetcrawl"
  python3 scripts/check_drive_files.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_grain_files.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_fireflies_files.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_tldv_files.py "${BINDIR}/meetcrawl"
  python3 -B scripts/check_circleback_files.py "${BINDIR}/meetcrawl"
  run_index_checks
  record_fixture_hashes "${fixture_sha256_file}.after"
  assert_fixture_hashes_unchanged "${fixture_sha256_file}.before" "${fixture_sha256_file}.after"
  run_mcp_check
  run_rebuild_hash
  run_metadata_deps_check
  run_unsupported_schema
  run_rule_refused title-regex 'title_regex = "standup", class = "restricted"' 'title_regex is not supported'
  run_rule_refused unknown-class 'source = "grain", class = "invalid"' 'unknown class'
  run_rule_refused unknown-kind 'source = "gmeet", class = "restricted"' 'unknown source kind'
  run_shareable_class
  run_export_privacy_class_refused
  run_registry_synthetic_test
  write_summary
  log "proof ok"
}

main "$@"
