#!/usr/bin/env bash
# scripts/hooks/a2a-subscribe-start.sh — SessionStart launcher for the A2A
# idle-wake subscriber (CD-756, part C).
#
# A SessionStart hook runs once and must return promptly, so it cannot hold the
# SSE connection itself. This launcher starts a2a-subscribe.sh DETACHED and
# exits. Gated by UKAR_AGENT_NAME (no-op for non-A2A sessions, zero overhead).
# Idempotent: skips if a subscriber is already running on this host.
set -uo pipefail

AGENT="${UKAR_AGENT_NAME:-}"
[ -n "$AGENT" ] || exit 0

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SUB="${HERE}/a2a-subscribe.sh"
[ -f "$SUB" ] || exit 0

# Avoid duplicate subscribers across overlapping sessions on the same host.
if pgrep -f "a2a-subscribe.sh" >/dev/null 2>&1; then exit 0; fi

nohup bash "$SUB" >/dev/null 2>&1 &
exit 0
