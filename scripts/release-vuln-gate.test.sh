#!/usr/bin/env bash
# Test for scripts/release-vuln-gate.sh (CD-SEC-GO-1-27-5-VULNS). Run: bash scripts/release-vuln-gate.test.sh
# Builds real binaries with the Go on PATH, packs them like package.sh and runs the gate with a stub scanner.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GATE="${HERE}/release-vuln-gate.sh"
command -v go >/dev/null || { echo "FAIL: go not found in PATH" >&2; exit 1; }

TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
failures=0
pass() { printf 'ok   %s\n' "$1"; }
fail() { printf 'FAIL %s\n' "$1" >&2; failures=$((failures + 1)); }

mkdir -p "${TMP}/prog"
printf 'module gatecheck\n\ngo 1.21\n' > "${TMP}/prog/go.mod"
printf 'package main\n\nfunc main() {}\n' > "${TMP}/prog/main.go"
BUILT_BY="$(cd "${TMP}/prog" && GOTOOLCHAIN=local go env GOVERSION)"
printf 'module x\n\ngo 1.21\n\ntoolchain %s\n' "${BUILT_BY}" > "${TMP}/go.mod"
printf 'module x\n\ngo 1.21\n\ntoolchain go1.0.1\n' > "${TMP}/other.mod"

# make_release DIR BIN... -> DIR/ukar-vT-test.tar.gz with pkg/bin/<BIN> built by the Go on PATH
make_release() {
  local dir="$1"; shift
  mkdir -p "${dir}/stage/pkg/bin"
  for b in "$@"; do (cd "${TMP}/prog" && GOTOOLCHAIN=local CGO_ENABLED=0 go build -o "${dir}/stage/pkg/bin/${b}" .); done
  tar -czf "${dir}/ukar-vT-test.tar.gz" -C "${dir}/stage" pkg
  rm -rf "${dir}/stage"
}

printf '#!/usr/bin/env bash\necho "stub scan $*"\nexit 0\n' > "${TMP}/scan-ok"
printf '#!/usr/bin/env bash\necho "Vulnerability #1: GO-0000-0000"\nexit 3\n' > "${TMP}/scan-finding"
chmod +x "${TMP}/scan-ok" "${TMP}/scan-finding"

run_gate() { GO_MOD="$2" GOVULNCHECK="$3" bash "${GATE}" "$1" >"${TMP}/out" 2>&1; }

make_release "${TMP}/good" ukar-core ukar-install
make_release "${TMP}/partial" ukar-core
mkdir -p "${TMP}/empty"

# 1. both binaries, right toolchain, clean scan: accepted, sha256 printed
if run_gate "${TMP}/good" "${TMP}/go.mod" "${TMP}/scan-ok" && grep -q 'ukar-install sha256 ' "${TMP}/out"; then pass "accepts a clean release and prints the sha256"; else fail "rejected a clean release: $(cat "${TMP}/out")"; fi

# 2. the scanner reports a finding (exit 3): refused
if run_gate "${TMP}/good" "${TMP}/go.mod" "${TMP}/scan-finding"; then fail "accepted a release with a finding"
elif grep -q 'govulncheck failed on ukar-core' "${TMP}/out"; then pass "refuses a release with a finding"
else fail "wrong message for a finding: $(cat "${TMP}/out")"; fi

# 3. an archive without ukar-install: refused
if run_gate "${TMP}/partial" "${TMP}/go.mod" "${TMP}/scan-ok"; then fail "accepted an archive without ukar-install"
elif grep -q 'expected one bin/ukar-install, found 0' "${TMP}/out"; then pass "refuses an archive without ukar-install"
else fail "wrong message for a missing binary: $(cat "${TMP}/out")"; fi

# 4. go.mod names another toolchain: refused
if run_gate "${TMP}/good" "${TMP}/other.mod" "${TMP}/scan-ok"; then fail "accepted a binary built by another toolchain"
elif grep -q 'requires go1.0.1' "${TMP}/out"; then pass "refuses a binary built by another toolchain"
else fail "wrong message for a toolchain mismatch: $(cat "${TMP}/out")"; fi

# 5. no archive in the folder: refused (fail closed)
if run_gate "${TMP}/empty" "${TMP}/go.mod" "${TMP}/scan-ok"; then fail "accepted an empty release folder"
elif grep -q 'no ukar-\*.tar.gz or ukar-\*.zip' "${TMP}/out"; then pass "refuses an empty release folder"
else fail "wrong message for an empty folder: $(cat "${TMP}/out")"; fi

(( failures == 0 )) || { echo "${failures} test(s) failed" >&2; exit 1; }
echo "all release-vuln-gate tests passed"
