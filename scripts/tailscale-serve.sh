#!/usr/bin/env bash
# tailscale-serve.sh — Manage Tailscale HTTPS Serve for remote UKAR MCP agents (CD-TNET-03).
# Usage:
#   bash scripts/tailscale-serve.sh [--status | --enable | --disable] [--port 6583] [--https-port 443] [--host <magicdns>] [--dry-run]

set -euo pipefail

ACTION="status"
PORT="6583"
HTTPS_PORT="443"
HOST=""
DRY_RUN="0"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --status) ACTION="status"; shift ;;
    --enable) ACTION="enable"; shift ;;
    --disable) ACTION="disable"; shift ;;
    --port) PORT="${2:?missing value for --port}"; shift 2 ;;
    --https-port) HTTPS_PORT="${2:?missing value for --https-port}"; shift 2 ;;
    --host) HOST="${2:?missing value for --host}"; shift 2 ;;
    --dry-run) DRY_RUN="1"; shift ;;
    -h|--help)
      sed -n '2,4p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

detect_host() {
  if [[ -n "$HOST" ]]; then
    printf '%s\n' "$HOST"
    return 0
  fi
  if ! command -v tailscale >/dev/null 2>&1; then
    echo "Error: tailscale CLI not found. Pass --host <machine.tailnet.ts.net> or install Tailscale." >&2
    return 1
  fi
  local status_json dns=""
  status_json="$(tailscale status --json)"
  if command -v jq >/dev/null 2>&1; then
    dns="$(printf '%s' "$status_json" | jq -r '.Self.DNSName // ""' | sed 's/\.$//')"
  elif command -v node >/dev/null 2>&1; then
    dns="$(printf '%s' "$status_json" | node -e 'const fs=require("fs");const d=JSON.parse(fs.readFileSync(0,"utf8"));process.stdout.write(((d.Self||{}).DNSName||"").replace(/\.$/,""));')"
  elif command -v python3 >/dev/null 2>&1; then
    dns="$(printf '%s' "$status_json" | python3 -c 'import json,sys; d=json.load(sys.stdin); print((d.get("Self") or {}).get("DNSName","").rstrip("."))')"
  else
    echo "Error: install jq, node, or python3 to auto-detect Self.DNSName, or pass --host <machine.tailnet.ts.net>." >&2
    return 1
  fi
  if [[ -z "$dns" ]]; then
    echo "Error: could not read Self.DNSName from tailscale status --json" >&2
    return 1
  fi
  printf '%s\n' "$dns"
}

print_guidance() {
  local dns="$1"
  local base_url="https://${dns}"
  if [[ "$HTTPS_PORT" != "443" ]]; then
    base_url="https://${dns}:${HTTPS_PORT}"
  fi
  cat <<EOF

Next steps for external remote agents (GrokBot, GeminiTasks, remote harnesses):
1. Set on the ukar-core host and restart ukar-core (for example: ukar-core service restart):
     export UKAR_CONSOLE_ALLOWED_HOSTS="${dns}"
     export UKAR_MCP_RATE_LIMIT_RPM="120"
     export UKAR_MCP_RATE_LIMIT_BURST="30"
2. Create one least-privilege API key per remote agent:
     ukar-core api-key create --name <agent-name> --workspaces <workspace-id> --profiles code,kanban,workspace,data
3. Register a remote harness (example):
     node scripts/register-all.js --harness all --transport http --base-url "${base_url}" --api-key "<KEY>"
4. Verify end-to-end connectivity without exposing secrets:
     ukar-core remote-probe --url "${base_url}" --key "<KEY>" --profile core --workspace <workspace-id>
EOF
}

case "$ACTION" in
  status)
    if [[ "$DRY_RUN" == "1" ]]; then
      echo "[dry-run] tailscale serve status"
    else
      if ! command -v tailscale >/dev/null 2>&1; then
        echo "Error: tailscale CLI not found." >&2
        exit 1
      fi
      tailscale serve status
    fi
    ;;
  enable)
    DNS="$(detect_host)"
    CMD=(tailscale serve --bg --https="$HTTPS_PORT" "http://127.0.0.1:${PORT}")
    if [[ "$DRY_RUN" == "1" ]]; then
      echo "[dry-run] ${CMD[*]}"
    else
      if ! command -v tailscale >/dev/null 2>&1; then
        echo "Error: tailscale CLI not found." >&2
        exit 1
      fi
      "${CMD[@]}"
    fi
    print_guidance "$DNS"
    ;;
  disable)
    CMD=(tailscale serve --https="$HTTPS_PORT" off)
    if [[ "$DRY_RUN" == "1" ]]; then
      echo "[dry-run] ${CMD[*]}"
    else
      if ! command -v tailscale >/dev/null 2>&1; then
        echo "Error: tailscale CLI not found." >&2
        exit 1
      fi
      "${CMD[@]}"
    fi
    ;;
esac
