#!/usr/bin/env bash
# Test for scripts/lib/go-toolchain.sh (CD-RELEASE-0-5-8). Run: bash scripts/lib/go-toolchain.test.sh
# Builds a real binary with the Go on PATH and checks it against go.mod fixtures that name other versions.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${HERE}/../.." && pwd)"
# shellcheck source=go-toolchain.sh
source "${HERE}/go-toolchain.sh"
command -v go >/dev/null || { echo "FAIL: go not found in PATH" >&2; exit 1; }

TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
failures=0
pass() { printf 'ok   %s\n' "$1"; }
fail() { printf 'FAIL %s\n' "$1" >&2; failures=$((failures + 1)); }

mkdir -p "${TMP}/prog"
printf 'module toolchaincheck\n\ngo 1.21\n' > "${TMP}/prog/go.mod"
printf 'package main\n\nfunc main() {}\n' > "${TMP}/prog/main.go"
(cd "${TMP}/prog" && GOTOOLCHAIN=local CGO_ENABLED=0 go build -o "${TMP}/built" .)
BUILT_BY="$(cd "${TMP}/prog" && GOTOOLCHAIN=local go env GOVERSION)"

gomod_with() { printf 'module x\n\ngo 1.21\n\ntoolchain %s\n' "$1" > "${TMP}/$2"; }

# 1. the toolchain line equals the version that built the binary: accepted
gomod_with "${BUILT_BY}" same.mod
if assert_binary_toolchain "${TMP}/same.mod" "${TMP}/built" 2>"${TMP}/err1"; then pass "accepts a binary built by the toolchain line (${BUILT_BY})"; else fail "rejected a matching binary: $(cat "${TMP}/err1")"; fi

# 2. go.mod names another version than the one that built the binary: refused, both versions named
gomod_with "go1.0.1" other.mod
if assert_binary_toolchain "${TMP}/other.mod" "${TMP}/built" 2>"${TMP}/err2"; then fail "accepted a binary built by ${BUILT_BY} against toolchain go1.0.1"
elif grep -q "built by ${BUILT_BY}" "${TMP}/err2" && grep -q "requires go1.0.1" "${TMP}/err2"; then pass "refuses a binary built by another version and names both"
else fail "refused without naming both versions: $(cat "${TMP}/err2")"; fi

# 3. go.mod without a toolchain line: refused (fail closed)
printf 'module x\n\ngo 1.21\n' > "${TMP}/none.mod"
if assert_binary_toolchain "${TMP}/none.mod" "${TMP}/built" 2>"${TMP}/err3"; then fail "accepted a go.mod with no toolchain line"
elif grep -q "no toolchain line" "${TMP}/err3"; then pass "refuses a go.mod without a toolchain line"
else fail "wrong message for a missing toolchain line: $(cat "${TMP}/err3")"; fi

# 4. the file is not a Go binary: refused
printf 'not a binary\n' > "${TMP}/text"
if assert_binary_toolchain "${TMP}/same.mod" "${TMP}/text" 2>"${TMP}/err4"; then fail "accepted a file that is not a Go binary"
else pass "refuses a file that is not a Go binary"; fi

# 5. the binary is missing: refused
if assert_binary_toolchain "${TMP}/same.mod" "${TMP}/absent" 2>"${TMP}/err5"; then fail "accepted a missing binary"
else pass "refuses a missing binary"; fi

# 6. the repository go.mod carries a toolchain line that package.sh can compare against
repo_tc="$(go_mod_toolchain "${REPO_ROOT}/go.mod")"
if [[ "${repo_tc}" == go1.* ]]; then pass "repository go.mod toolchain line is ${repo_tc}"; else fail "repository go.mod has no usable toolchain line (got '${repo_tc}')"; fi

if [[ "${failures}" -gt 0 ]]; then echo "${failures} check(s) failed" >&2; exit 1; fi
echo "all checks passed"
