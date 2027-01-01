#!/usr/bin/env bash
# Offline test for render.sh: feeds a fixture SHA256SUMS + dummy env, then
# asserts the rendered output has no leftover placeholders and embeds the shas.
# No brew/winget CLI required.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT

VER="9.9.9"
ARM="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
AMD="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
LARM="cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
LAMD="dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
WIN="eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

cat > "${TMP}/SHA256SUMS" <<EOF
${ARM}  ukar-v${VER}-mac-apple-silicon.tar.gz
${AMD}  ukar-v${VER}-mac-intel.tar.gz
${LARM}  ukar-v${VER}-linux-arm64.tar.gz
${LAMD}  *ukar-v${VER}-linux-x86_64.tar.gz
${WIN}  ukar-v${VER}-windows.zip
EOF

fail() { echo "FAIL: $1" >&2; exit 1; }

# Verify both VERSION="v${VER}" and VERSION="${VER}" (without leading v).
for input_ver in "v${VER}" "${VER}"; do
  VERSION="${input_ver}" \
    SHA256SUMS_FILE="${TMP}/SHA256SUMS" OUT_DIR="${TMP}/out" \
    bash "${HERE}/render.sh" >/dev/null

  # No placeholders remain.
  if grep -REn '@[A-Z0-9_]+@' "${TMP}/out" >/dev/null 2>&1; then
    fail "leftover placeholders in output for VERSION=${input_ver}"
  fi

  # Verify both Homebrew formulas carry all four unix SHAs, exact GitHub Release URLs,
  # valid Ruby syntax (when ruby is available), and zero forbidden tap constructs.
  EXPECTED_BASE="https://github.com/samuraisatoshi/ukar/releases/download/v${VER}"
  for rb in "${TMP}/out/brew/ukar.rb" "${TMP}/out/brew/ukar-core.rb"; do
    test -s "${rb}" || fail "missing rendered formula: ${rb}"
    grep -Fq "${ARM}" "${rb}" || fail "mac-apple-silicon sha missing in ${rb}"
    grep -Fq "${AMD}" "${rb}" || fail "mac-intel sha missing in ${rb}"
    grep -Fq "${LARM}" "${rb}" || fail "linux-arm64 sha missing in ${rb}"
    grep -Fq "${LAMD}" "${rb}" || fail "linux-x86_64 sha missing in ${rb}"
    grep -Fq "version \"${VER}\"" "${rb}" || fail "version missing in ${rb}"
    grep -Fq "${EXPECTED_BASE}/ukar-v${VER}-mac-apple-silicon.tar.gz" "${rb}" || fail "mac-apple-silicon URL missing in ${rb}"
    grep -Fq "${EXPECTED_BASE}/ukar-v${VER}-mac-intel.tar.gz" "${rb}" || fail "mac-intel URL missing in ${rb}"
    grep -Fq "${EXPECTED_BASE}/ukar-v${VER}-linux-arm64.tar.gz" "${rb}" || fail "linux-arm64 URL missing in ${rb}"
    grep -Fq "${EXPECTED_BASE}/ukar-v${VER}-linux-x86_64.tar.gz" "${rb}" || fail "linux-x86_64 URL missing in ${rb}"
    grep -Fq "libexec.install" "${rb}" || fail "libexec.install missing in ${rb}"
    grep -Fq "bin.install_symlink" "${rb}" || fail "bin.install_symlink missing in ${rb}"
    if command -v ruby >/dev/null 2>&1; then
      ruby -c "${rb}" >/dev/null || fail "ruby syntax check failed for ${rb}"
    fi
    for bad in 'system "curl' "system 'curl" '`' '%x(' 'eval('; do
      if grep -Fq "${bad}" "${rb}"; then
        fail "forbidden tap construct '${bad}' found in ${rb}"
      fi
    done
  done

  # winget installer carries the UPPERCASE windows sha and exact GitHub Release URL.
  WIN_UP="$(printf '%s' "${WIN}" | tr '[:lower:]' '[:upper:]')"
  grep -Fq "${WIN_UP}" "${TMP}/out/winget/Ukar.UkarCore.installer.yaml" || fail "windows sha (upper) missing in winget"
  grep -Fq "${EXPECTED_BASE}/ukar-v${VER}-windows.zip" "${TMP}/out/winget/Ukar.UkarCore.installer.yaml" || fail "windows release URL missing in winget"
  grep -Fq "ukar-v${VER}-windows/bin/ukar-core.exe" "${TMP}/out/winget/Ukar.UkarCore.installer.yaml" || fail "windows relative path missing in winget"

  # Conda CEP-14 recipe carries all 5 SHAs (lowercase for Windows), exact URLs, and binary_relocation: false.
  CREC="${TMP}/out/conda/recipe.yaml"
  test -s "${CREC}" || fail "missing rendered conda recipe: ${CREC}"
  grep -Fq "version: \"${VER}\"" "${CREC}" || fail "version missing in conda recipe"
  grep -Fq "${ARM}" "${CREC}" || fail "mac-apple-silicon sha missing in conda recipe"
  grep -Fq "${AMD}" "${CREC}" || fail "mac-intel sha missing in conda recipe"
  grep -Fq "${LARM}" "${CREC}" || fail "linux-arm64 sha missing in conda recipe"
  grep -Fq "${LAMD}" "${CREC}" || fail "linux-x86_64 sha missing in conda recipe"
  grep -Fq "${WIN}" "${CREC}" || fail "windows lowercase sha missing in conda recipe"
  grep -Fq "binary_relocation: false" "${CREC}" || fail "binary_relocation: false missing in conda recipe"
  grep -Fq "${EXPECTED_BASE}/ukar-v${VER}-windows.zip" "${CREC}" || fail "windows release URL missing in conda recipe"
done

# Double leading 'vv' must fail closed.
if VERSION="vv${VER}" SHA256SUMS_FILE="${TMP}/SHA256SUMS" OUT_DIR="${TMP}/out" bash "${HERE}/render.sh" >/dev/null 2>&1; then
  fail "render.sh must reject double-prefixed version vv${VER}"
fi

echo "render_test: PASS"
