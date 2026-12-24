#!/usr/bin/env bash
# Fail-closed release vulnerability gate: bash scripts/release-vuln-gate.sh [RELEASE_DIR]; env GOVULNCHECK, GO_MOD (tests).
# Spec: vault 12-Scope-Docs/CD-SEC-GO-1-27-5-VULNS.md, section Operation step 4.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=lib/go-toolchain.sh
source "${ROOT}/scripts/lib/go-toolchain.sh"

GOVULNCHECK_VERSION="v1.11.0"
RELEASE_DIR="${1:-${ROOT}/dist/release}"
GO_MOD="${GO_MOD:-${ROOT}/go.mod}"
GOVULNCHECK="${GOVULNCHECK:-}"
BINARIES=(ukar-core ukar-install)

die() { echo "[release-vuln-gate] FAIL: $*" >&2; exit 1; }
log() { echo "[release-vuln-gate] $*"; }

sha256_of() {
  if command -v sha256sum >/dev/null; then sha256sum "$1" | awk '{print $1}'; else shasum -a 256 "$1" | awk '{print $1}'; fi
}

WORK="$(mktemp -d)"
trap 'rm -rf "${WORK}"' EXIT

if [[ -z "${GOVULNCHECK}" ]]; then
  command -v go >/dev/null || die "go not found in PATH"
  GOBIN="${WORK}/gobin" go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" \
    || die "cannot install govulncheck ${GOVULNCHECK_VERSION}"
  GOVULNCHECK="${WORK}/gobin/govulncheck"
fi
[[ -x "${GOVULNCHECK}" ]] || die "govulncheck is not executable: ${GOVULNCHECK}"
[[ -d "${RELEASE_DIR}" ]] || die "release folder not found: ${RELEASE_DIR}"

shopt -s nullglob
archives=("${RELEASE_DIR}"/ukar-*.tar.gz "${RELEASE_DIR}"/ukar-*.zip)
shopt -u nullglob
(( ${#archives[@]} > 0 )) || die "no ukar-*.tar.gz or ukar-*.zip in ${RELEASE_DIR}"

scanned=0
for archive in "${archives[@]}"; do
  name="$(basename "${archive}")"
  dest="${WORK}/unpack/${name}"
  mkdir -p "${dest}"
  case "${name}" in
    *.tar.gz) tar -xzf "${archive}" -C "${dest}" || die "cannot unpack ${name}" ;;
    *.zip) unzip -q "${archive}" -d "${dest}" || die "cannot unpack ${name}" ;;
  esac
  for bin in "${BINARIES[@]}"; do
    found=()
    while IFS= read -r f; do found+=("${f}"); done < <(find "${dest}" -type f \( -path "*/bin/${bin}" -o -path "*/bin/${bin}.exe" \))
    (( ${#found[@]} == 1 )) || die "${name}: expected one bin/${bin}, found ${#found[@]}"
    file="${found[0]}"
    assert_binary_toolchain "${GO_MOD}" "${file}" || die "${name}: ${bin} was not built by the go.mod toolchain"
    log "${name}: ${bin} sha256 $(sha256_of "${file}") $(go version "${file}" | awk '{print $NF}')"
    "${GOVULNCHECK}" -mode=binary "${file}" || die "${name}: govulncheck failed on ${bin} (finding or scan error)"
    scanned=$((scanned + 1))
  done
done
log "OK: ${scanned} binaries in ${#archives[@]} archives, no reachable vulnerability"
