#!/usr/bin/env bash
# Proves a release package ships a working web console (CD-RELEASE-PACKAGE-BUILDS-AND-VERIFIES-SPA).
# Run from anywhere: scripts/verify-package-spa.sh --help
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
log()  { printf '\033[0;34m[verify]\033[0m %s\n' "$*"; }
ok()   { printf '\033[0;32m[ok]\033[0m %s\n' "$*"; }
warn() { printf '\033[0;33m[warn]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; exit 1; }
# shellcheck source=lib/spa-build.sh
source "${REPO_ROOT}/scripts/lib/spa-build.sh"

EMBEDDED_TEST="TestEmbeddedSPA_ServesEveryReferencedAsset"
TMP_ROOT="${TMPDIR:-/tmp}"
TMP_ROOT="${TMP_ROOT%/}"
BOOT_TIMEOUT="${UKAR_VERIFY_BOOT_TIMEOUT:-120}"
WORK=""
CORE_PID=""
PORT=""
F_STATUS=""
F_CTYPE=""

usage() {
  cat <<'EOF'
Usage:
  UKAR_VERIFY_PG_DSN='<throwaway database DSN>' scripts/verify-package-spa.sh [--archive FILE | --dist-dir DIR]
  scripts/verify-package-spa.sh --embedded-only
  scripts/verify-package-spa.sh --list-refs INDEX_HTML

Default mode (packaged-binary smoke): extracts the host-platform release archive, starts its
bin/ukar-core on a free 127.0.0.1 port, fetches /web/ and every /web/assets/* file that index.html
references (each must answer 200 and be the asset, not the SPA fallback), then stops the process.
  UKAR_VERIFY_PG_DSN   REQUIRED. DSN of a THROWAWAY Postgres database (pgvector available): ukar-core
                      applies every migration to it at boot. UKAR_PG_DSN is deliberately never read.
  UKAR_VERIFY_BOOT_TIMEOUT   seconds to wait for /web/ to answer after the start (default 120)
  --archive FILE      the .tar.gz to verify (must be built for this host)
  --dist-dir DIR      where to find it (default dist/release; picks the host-platform archive)

--embedded-only: needs no database. Compiles the SPA currently on disk into the webui package and
runs a Go test that serves it through the real SPA registration (httptest) and fetches index.html
plus every asset it references. Run `make build-web` first. It does NOT test a packaged binary
and prints "EMBEDDED-ONLY: packaged-binary smoke NOT run".

--list-refs FILE: parse FILE and print the local files it references (no database, no network);
fails when it references none.

Without UKAR_VERIFY_PG_DSN and without --embedded-only the script exits non-zero (2): never a silent pass.
EOF
}

host_label() {
  case "$(uname -s)/$(uname -m)" in
    Darwin/arm64)  echo "mac-apple-silicon" ;;
    Darwin/x86_64) echo "mac-intel" ;;
    Linux/x86_64)  echo "linux-x86_64" ;;
    Linux/aarch64|Linux/arm64) echo "linux-arm64" ;;
    *) die "no release archive label for host $(uname -s)/$(uname -m)" ;;
  esac
}

cleanup() {
  local rc=$? i
  if [[ -n "${CORE_PID}" ]] && kill -0 "${CORE_PID}" 2>/dev/null; then
    kill "${CORE_PID}" 2>/dev/null || true
    for i in 1 2 3 4 5 6 7 8 9 10 11 12; do
      kill -0 "${CORE_PID}" 2>/dev/null || break
      sleep 1
    done
    if kill -0 "${CORE_PID}" 2>/dev/null; then kill -9 "${CORE_PID}" 2>/dev/null || true; fi
    wait "${CORE_PID}" 2>/dev/null || true
  fi
  if [[ -n "${WORK}" && "${WORK}" == */ukar-verify-spa.* && -d "${WORK}" ]]; then rm -rf "${WORK}"; fi
  exit "${rc}"
}

fail_with_core_log() {
  spa_err "$*"
  if [[ -n "${WORK}" && -f "${WORK}/core.log" ]]; then
    printf '%s\n' "--- last lines of ukar-core output ---" >&2
    tail -n 40 "${WORK}/core.log" >&2 || true
  fi
  exit 1
}

pick_free_port() {
  local p i
  for i in $(seq 1 60); do
    p=$((20000 + RANDOM % 30000))
    if ! (exec 3<>"/dev/tcp/127.0.0.1/${p}") 2>/dev/null; then echo "${p}"; return 0; fi
  done
  return 1
}

# fetch URL OUT — GET without following redirects; sets F_STATUS and F_CTYPE.
fetch() {
  local url="$1" out="$2"
  F_STATUS="$(curl -sS -o "${out}.body" -D "${out}.hdr" -w '%{http_code}' --max-time 15 "${url}")" \
    || fail_with_core_log "GET ${url} failed (connection error)"
  F_CTYPE="$(tr -d '\r' < "${out}.hdr" | awk 'tolower($1)=="content-type:" {sub(/^[^:]*:[ ]*/, ""); print; exit}')"
}

find_archive() {
  local dist="$1" label cands=()
  label="$(host_label)"
  shopt -s nullglob
  cands=("${dist}"/ukar-*-"${label}".tar.gz)
  shopt -u nullglob
  [[ ${#cands[@]} -eq 1 ]] || die "expected exactly one ukar-*-${label}.tar.gz in ${dist} (found ${#cands[@]}); build it with: bash scripts/package.sh --host-only, or pass --archive FILE"
  printf '%s' "${cands[0]}"
}

start_core() {
  local bin="$1" root="$2"
  PORT="$(pick_free_port)" || die "no free 127.0.0.1 port found"
  mkdir -p "${WORK}/home" "${WORK}/tmp" "${WORK}/vault" "${WORK}/handoffs" "${WORK}/gradle" "${WORK}/files" "${WORK}/worktrees"
  log "starting the packaged ukar-core on 127.0.0.1:${PORT} (clean environment, DSN from UKAR_VERIFY_PG_DSN [MASKED])"
  (cd "${root}" && exec env -i PATH="${PATH}" HOME="${WORK}/home" TMPDIR="${WORK}/tmp" \
    UKAR_PG_DSN="${UKAR_VERIFY_PG_DSN}" UKAR_ADDR="127.0.0.1:${PORT}" UKAR_UDS_PATH="${WORK}/ukar.sock" \
    VAULT_BASE_PATH="${WORK}/vault" HANDOFF_BASE_PATH="${WORK}/handoffs" GRADLE_BASE_PATH="${WORK}/gradle" \
    FILE_BASE_PATH="${WORK}/files" UKAR_ANALYZE_BASE="${WORK}/files" WORKTREE_BASE_PATH="${WORK}/worktrees" \
    UKAR_WORKSPACE_ID="rc-verify" REPO_ROOT="${root}" UKAR_ORACLE_GUIDES_PATH="${root}/docs/oracle-guides" \
    "${bin}" >"${WORK}/core.log" 2>&1) &
  CORE_PID=$!
}

wait_ready() {
  local i
  [[ "${BOOT_TIMEOUT}" =~ ^[0-9]+$ ]] || die "UKAR_VERIFY_BOOT_TIMEOUT must be a number of seconds, got '${BOOT_TIMEOUT}'"
  for ((i = 0; i < BOOT_TIMEOUT * 2; i++)); do
    kill -0 "${CORE_PID}" 2>/dev/null || fail_with_core_log "ukar-core exited before serving /web/ (database unreachable or migrations failed?)"
    if curl -fsS -o /dev/null --max-time 2 "http://127.0.0.1:${PORT}/web/" 2>/dev/null; then return 0; fi
    sleep 0.5
  done
  fail_with_core_log "ukar-core did not serve /web/ within ${BOOT_TIMEOUT}s"
}

smoke_packaged_binary() {
  local dist="${1}" archive="${2}" bin root ver refs ref bad=0 count=0
  [[ -n "${UKAR_VERIFY_PG_DSN:-}" ]] || {
    spa_err "UKAR_VERIFY_PG_DSN is not set: the packaged-binary smoke needs a throwaway Postgres database (ukar-core applies migrations at boot)."
    spa_err "Set it, or use --embedded-only for the database-free check (it does NOT test the packaged binary)."
    usage >&2
    exit 2
  }
  command -v curl >/dev/null 2>&1 || die "curl not found in PATH"
  command -v tar  >/dev/null 2>&1 || die "tar not found in PATH"
  [[ -n "${archive}" ]] || archive="$(find_archive "${dist}")"
  [[ -f "${archive}" ]] || die "archive not found: ${archive}"

  WORK="$(mktemp -d "${TMP_ROOT}/ukar-verify-spa.XXXXXX")"
  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  mkdir -p "${WORK}/pkg"
  log "extracting ${archive}"
  tar -xzf "${archive}" -C "${WORK}/pkg" || die "could not extract ${archive}"
  bin="$(find "${WORK}/pkg" -maxdepth 3 -type f -path '*/bin/ukar-core' | sed -n '1p')"
  [[ -n "${bin}" ]] || die "${archive} holds no bin/ukar-core"
  root="$(dirname "$(dirname "${bin}")")"
  ver="$("${bin}" --version 2>&1)" || die "${bin} is not runnable on this host (archive built for another platform?)"
  log "packaged binary version: ${ver}"

  start_core "${bin}" "${root}"
  wait_ready

  fetch "http://127.0.0.1:${PORT}/web/" "${WORK}/index"
  [[ "${F_STATUS}" == "200" ]] || fail_with_core_log "GET /web/ answered ${F_STATUS}, want 200"
  case "${F_CTYPE}" in text/html*) ;; *) fail_with_core_log "GET /web/ Content-Type is '${F_CTYPE}', want text/html" ;; esac
  refs="$(spa_list_refs "${WORK}/index.body")" || fail_with_core_log "the served index.html has a reference that cannot resolve under ${SPA_MOUNT}"
  spa_assert_refs_nonvacuous "${refs}" "the index.html served by the packaged binary"

  while IFS= read -r ref; do
    count=$((count + 1))
    fetch "http://127.0.0.1:${PORT}${SPA_MOUNT}${ref}" "${WORK}/asset"
    if [[ "${F_STATUS}" != "200" ]]; then
      spa_err "GET ${SPA_MOUNT}${ref} answered ${F_STATUS}, want 200"; bad=$((bad + 1)); continue
    fi
    case "${ref}" in
      *.html) ;;
      *) case "${F_CTYPE}" in text/html*) spa_err "GET ${SPA_MOUNT}${ref} returned HTML (SPA fallback), not the asset"; bad=$((bad + 1)); continue ;; esac ;;
    esac
    [[ -s "${WORK}/asset.body" ]] || { spa_err "GET ${SPA_MOUNT}${ref} returned an empty body"; bad=$((bad + 1)); continue; }
    ok "200 ${SPA_MOUNT}${ref} (${F_CTYPE})"
  done <<< "${refs}"
  [[ "${bad}" -eq 0 ]] || fail_with_core_log "${bad} of ${count} referenced asset(s) failed"
  ok "PACKAGED-BINARY SMOKE PASSED: ${SPA_MOUNT} and ${count} referenced asset(s) answered 200 from $(basename "${archive}")"
}

embedded_only() {
  local out
  trap 'rc=$?; printf "EMBEDDED-ONLY: packaged-binary smoke NOT run (embedded-FS check %s)\n" "$([[ ${rc} -eq 0 ]] && echo PASSED || echo FAILED)"; exit "${rc}"' EXIT
  command -v go >/dev/null 2>&1 || die "go not found in PATH"
  if spa_on_disk_is_placeholder; then
    die "${SPA_REL_INDEX} is still the tracked placeholder: run 'make build-web' first (the embedded check serves what is on disk)"
  fi
  spa_verify_build "${REPO_ROOT}/${SPA_REL_DIR}"
  out="$(mktemp "${TMP_ROOT}/ukar-verify-spa-test.XXXXXX")"
  log "go test -run ${EMBEDDED_TEST} ./internal/infra/webui/ (embeds the SPA currently on disk)"
  if ! (cd "${REPO_ROOT}" && CGO_ENABLED=0 go test -mod=mod -count=1 -v -run "^${EMBEDDED_TEST}\$" ./internal/infra/webui/) >"${out}" 2>&1; then
    tail -n 60 "${out}" >&2; rm -f "${out}"
    die "embedded SPA test FAILED: an asset referenced by the embedded index.html is not served"
  fi
  if ! grep -q -- "--- PASS: ${EMBEDDED_TEST}" "${out}"; then
    tail -n 30 "${out}" >&2; rm -f "${out}"
    die "go test exited 0 but never reported '--- PASS: ${EMBEDDED_TEST}' (test missing or filtered out)"
  fi
  rm -f "${out}"
  ok "embedded SPA test passed: index.html and every referenced asset served 200 from the embedded FS"
}

list_refs() {
  local file="$1" refs
  refs="$(spa_list_refs "${file}")" || exit 1
  spa_assert_refs_nonvacuous "${refs}" "${file}"
  printf '%s\n' "${refs}"
}

main() {
  local mode="smoke" archive="" dist="${REPO_ROOT}/dist/release" list_file=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --embedded-only) mode="embedded"; shift ;;
      --list-refs) [[ $# -ge 2 ]] || { usage >&2; exit 2; }; mode="list"; list_file="$2"; shift 2 ;;
      --archive) [[ $# -ge 2 ]] || { usage >&2; exit 2; }; archive="$2"; shift 2 ;;
      --dist-dir) [[ $# -ge 2 ]] || { usage >&2; exit 2; }; dist="$2"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) spa_err "unknown argument: $1"; usage >&2; exit 2 ;;
    esac
  done
  case "${mode}" in
    embedded) embedded_only ;;
    list) list_refs "${list_file}" ;;
    *) smoke_packaged_binary "${dist}" "${archive}" ;;
  esac
}

main "$@"
