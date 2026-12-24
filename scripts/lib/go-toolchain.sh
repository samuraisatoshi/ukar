#!/usr/bin/env bash
# Fail-closed Go toolchain check for release builds (CD-RELEASE-0-5-8); sourced by scripts/package.sh.
# A binary built by another Go than the go.mod toolchain line must stop the release, never ship quietly.

# go_mod_toolchain GO_MOD -> prints the version on the toolchain line (for example go1.27.4), empty when absent.
go_mod_toolchain() {
  awk '$1 == "toolchain" { print $2; exit }' "$1"
}

# assert_binary_toolchain GO_MOD BINARY -> 0 only when BINARY was built by the toolchain GO_MOD names.
assert_binary_toolchain() {
  local gomod="$1" bin="$2" want out got
  [[ -f "${gomod}" ]] || { echo "go.mod not found: ${gomod}" >&2; return 1; }
  [[ -f "${bin}" ]] || { echo "binary not found: ${bin}" >&2; return 1; }
  want="$(go_mod_toolchain "${gomod}")"
  [[ -n "${want}" ]] || { echo "go.mod has no toolchain line: ${gomod}" >&2; return 1; }
  out="$(go version "${bin}" 2>/dev/null)" || { echo "cannot read the Go version of ${bin}" >&2; return 1; }
  got="${out##*: }"
  [[ "${got}" == go* ]] || { echo "cannot read the Go version of ${bin}: ${out}" >&2; return 1; }
  [[ "${got}" == "${want}" ]] || { echo "toolchain mismatch: ${bin} was built by ${got}, go.mod requires ${want}" >&2; return 1; }
}
