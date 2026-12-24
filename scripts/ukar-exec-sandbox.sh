#!/usr/bin/env bash
# EP-071 W2 (CD-677) — run an ukar-exec script inside a rootless Podman sandbox.
# Least-privilege: read-only rootfs, dropped caps, no-new-privileges, resource
# limits, ephemeral. Mounts ONLY ukar-exec.js + the target script (read-only); the
# host FS is otherwise invisible/unwritable. Reaches ukar-core via
# host.containers.internal. Secret (UKAR_API_TOKEN) injected at runtime, never baked.
#
# Usage: scripts/ukar-exec-sandbox.sh <script.js>   (script does require("ukar-exec"))
set -euo pipefail

SCRIPT="${1:?uso: ukar-exec-sandbox.sh <script.js>}"
[ -f "$SCRIPT" ] || { echo "script nao encontrado: $SCRIPT" >&2; exit 1; }
SCRIPT_ABS="$(cd "$(dirname "$SCRIPT")" && pwd)/$(basename "$SCRIPT")"

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
EXEC_LIB="$REPO/mcp/ukar-exec.js"
[ -f "$EXEC_LIB" ] || { echo "ukar-exec.js ausente em $EXEC_LIB" >&2; exit 1; }

command -v podman >/dev/null 2>&1 || { echo "podman ausente no PATH" >&2; exit 1; }

IMAGE="${UKAR_SANDBOX_IMAGE:-node:22-alpine}"
CORE_URL="${UKAR_SANDBOX_CORE_URL:-http://host.containers.internal:6583}"

# Rootless, ephemeral, least-privilege. Default rootless network (validated to
# reach host.containers.internal). Egress-allowlist (only ukar-core) is a
# documented hardening follow-up.
exec podman run --rm \
  --read-only \
  --tmpfs /tmp:rw,size=16m,mode=1777 \
  --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --memory=256m --cpus=1 --pids-limit=128 \
  -e UKAR_CORE_URL="$CORE_URL" \
  -e UKAR_API_TOKEN="${UKAR_API_TOKEN:-}" \
  -e UKAR_WORKSPACE_ID="${UKAR_WORKSPACE_ID:-}" \
  -e NODE_PATH=/app \
  -v "$EXEC_LIB":/app/ukar-exec.js:ro \
  -v "$SCRIPT_ABS":/app/script.js:ro \
  -w /app \
  "$IMAGE" node /app/script.js
