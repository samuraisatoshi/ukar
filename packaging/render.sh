#!/usr/bin/env bash
# Render the Homebrew + winget manifest templates into packaging/out/ by filling
# @VERSION@/@BASE_URL@/@SHA_*@ placeholders from a SHA256SUMS file and env vars.
# Pure bash. Fail-fast: missing sums file, missing sha for a target, or any
# leftover @...@ placeholder aborts with a clear error. No secrets.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VERSION="${VERSION:?VERSION env required (e.g. 1.10.0)}"
VERSION="${VERSION#v}"
if [[ ! "${VERSION}" =~ ^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$ ]]; then
  echo "FATAL: invalid VERSION '${VERSION}' (expected semver like 1.10.0 or v1.10.0)" >&2
  exit 1
fi
BASE_URL="${BASE_URL:-https://github.com/samuraisatoshi/ukar/releases/download/v${VERSION}}"
SHA_FILE="${SHA256SUMS_FILE:-${HERE}/../dist/release/SHA256SUMS}"
OUT_DIR="${OUT_DIR:-${HERE}/out}"

[ -f "${SHA_FILE}" ] || { echo "FATAL: SHA256SUMS not found at ${SHA_FILE}" >&2; exit 1; }

# Escape replacement metacharacters for sed using '|' as delimiter.
sed_escape() {
  printf '%s' "$1" | sed -e 's/[\\&|]/\\&/g'
}

# sha_for <artifact-filename> -> prints the single matching lowercase sha256 or fails.
sha_for() {
  local f="$1" matches count
  matches="$(awk -v f="$f" '{name=$2; sub(/^\*/, "", name); if (name==f) print $1}' "${SHA_FILE}")"
  if [ -z "${matches}" ]; then
    echo "FATAL: no sha256 for '${f}' in ${SHA_FILE}" >&2
    exit 1
  fi
  count="$(printf '%s\n' "${matches}" | wc -l | tr -d ' ')"
  if [ "${count}" -ne 1 ]; then
    echo "FATAL: expected exactly 1 sha256 for '${f}' in ${SHA_FILE}, found ${count}" >&2
    exit 1
  fi
  printf '%s' "${matches}"
}

SHA_DARWIN_ARM64="$(sha_for "ukar-v${VERSION}-mac-apple-silicon.tar.gz")"
SHA_DARWIN_AMD64="$(sha_for "ukar-v${VERSION}-mac-intel.tar.gz")"
SHA_LINUX_ARM64="$(sha_for "ukar-v${VERSION}-linux-arm64.tar.gz")"
SHA_LINUX_AMD64="$(sha_for "ukar-v${VERSION}-linux-x86_64.tar.gz")"
# winget convention: uppercase hex; conda uses lowercase hex.
SHA_WINDOWS_AMD64_LOWER="$(sha_for "ukar-v${VERSION}-windows.zip")"
SHA_WINDOWS_AMD64="$(printf '%s' "${SHA_WINDOWS_AMD64_LOWER}" | tr '[:lower:]' '[:upper:]')"

ESC_VERSION="$(sed_escape "${VERSION}")"
ESC_BASE_URL="$(sed_escape "${BASE_URL}")"

rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}/brew" "${OUT_DIR}/winget" "${OUT_DIR}/conda"

render() { # <template> <dest>
  local tmpl="$1" dest="$2"
  sed \
    -e "s|@VERSION@|${ESC_VERSION}|g" \
    -e "s|@BASE_URL@|${ESC_BASE_URL}|g" \
    -e "s|@SHA_DARWIN_ARM64@|${SHA_DARWIN_ARM64}|g" \
    -e "s|@SHA_DARWIN_AMD64@|${SHA_DARWIN_AMD64}|g" \
    -e "s|@SHA_LINUX_ARM64@|${SHA_LINUX_ARM64}|g" \
    -e "s|@SHA_LINUX_AMD64@|${SHA_LINUX_AMD64}|g" \
    -e "s|@SHA_WINDOWS_AMD64@|${SHA_WINDOWS_AMD64}|g" \
    -e "s|@SHA_WINDOWS_AMD64_LOWER@|${SHA_WINDOWS_AMD64_LOWER}|g" \
    "${tmpl}" > "${dest}"
}

render "${HERE}/brew/ukar.rb.tmpl" "${OUT_DIR}/brew/ukar.rb"
render "${HERE}/brew/ukar-core.rb.tmpl" "${OUT_DIR}/brew/ukar-core.rb"
render "${HERE}/conda/recipe.yaml.tmpl" "${OUT_DIR}/conda/recipe.yaml"
for y in "${HERE}"/winget/*.yaml; do
  render "${y}" "${OUT_DIR}/winget/$(basename "${y}")"
done

# Fail-fast: no placeholder may survive.
if grep -REn '@[A-Z0-9_]+@' "${OUT_DIR}" >/dev/null 2>&1; then
  echo "FATAL: unresolved placeholders remain:" >&2
  grep -REn '@[A-Z0-9_]+@' "${OUT_DIR}" >&2
  exit 1
fi

echo "Rendered manifests -> ${OUT_DIR}/ (brew/ukar.rb, brew/ukar-core.rb, conda/recipe.yaml, winget/*.yaml)"
