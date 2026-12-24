#!/usr/bin/env bash
# Build ukar-cli and link it onto the user's PATH (EP-116 CD-1145).
# Usage: scripts/install-ukar-cli.sh [target-dir]
#   target-dir defaults to ~/.local/bin (must be on your PATH).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TARGET_DIR="${1:-$HOME/.local/bin}"
BINARY="${REPO_ROOT}/dist/ukar-cli"

echo "→ Building ukar-cli..."
(cd "${REPO_ROOT}" && go build -mod=mod -trimpath -o "${BINARY}" ./cmd/ukar-cli/...)

# macOS: sign to avoid the first-exec hang (same fix as ukar-core).
if [[ "$(uname)" == "Darwin" ]]; then
  codesign --force --sign - "${BINARY}" 2>/dev/null || true
fi

mkdir -p "${TARGET_DIR}"
ln -sf "${BINARY}" "${TARGET_DIR}/ukar-cli"
echo "  ✓ linked ${TARGET_DIR}/ukar-cli -> ${BINARY}"

case ":${PATH}:" in
  *":${TARGET_DIR}:"*) echo "  ✓ ${TARGET_DIR} is on your PATH" ;;
  *) echo "  ⚠ add ${TARGET_DIR} to your PATH: export PATH=\"${TARGET_DIR}:\$PATH\"" ;;
esac

echo "  → try: ukar-cli runbook list"
