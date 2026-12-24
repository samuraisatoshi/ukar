#!/usr/bin/env bash
# DEV-ONLY — Unix/macOS only. Production users: use `ukar-code` (npm @ukar/ukar bin, CD-733).
# ukar-claude.sh — launch Claude Code with token telemetry wired to ukar-core (CD-732).
#
# WHY A WRAPPER: Claude Code reads its OpenTelemetry exporter config from the
# environment at process init. Setting OTEL_* in .claude/settings.json does NOT
# reliably reach the exporter (verified: only CLAUDE_CODE_ENABLE_TELEMETRY
# propagates), so events never reach ukar-core. Exporting the full set in the
# shell before `claude` is the reliable mechanism — this is the "wiring at
# launch" the OTLP receiver (CD-673) was designed for.
#
# Effect: Claude Code emits `api_request` log events → POST /v1/logs on ukar-core
# → tokenmetrics.Record (dedup by request_id, CD-670) → cost US$ (ModelCostTable,
# CD-177), attributed to the workspace + the card in `doing` at launch time.
#
# Usage: ./scripts/ukar-claude.sh [claude args...]
set -uo pipefail

CORE="${UKAR_CORE_URL:-http://127.0.0.1:6583}"

# Telemetry exporter config — respect any value already set in the environment.
export CLAUDE_CODE_ENABLE_TELEMETRY="${CLAUDE_CODE_ENABLE_TELEMETRY:-1}"
export OTEL_LOGS_EXPORTER="${OTEL_LOGS_EXPORTER:-otlp}"
# Metrics signal carries the canonical token counter (claude_code.token.usage);
# delta temporality makes each export an increment so ukar-core (CD-734) can sum
# without double-counting a cumulative counter.
export OTEL_METRICS_EXPORTER="${OTEL_METRICS_EXPORTER:-otlp}"
export OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE="${OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE:-delta}"
export OTEL_EXPORTER_OTLP_PROTOCOL="${OTEL_EXPORTER_OTLP_PROTOCOL:-http/json}"
export OTEL_EXPORTER_OTLP_ENDPOINT="${OTEL_EXPORTER_OTLP_ENDPOINT:-$CORE}"

# Session-level attribution: resolve the workspace for $PWD (mirrors the MCP
# proxy), then the first card in `doing`. Best-effort — never blocks the launch.
ws=$(curl -s -m 3 -X POST "$CORE/tools/workspace.resolve-path" \
  -H 'Content-Type: application/json' -d "{\"path\":\"$PWD\"}" 2>/dev/null \
  | python3 -c "import sys,json
try: print(json.load(sys.stdin).get('workspace_id',''))
except Exception: print('')" 2>/dev/null || true)

if [ -n "$ws" ]; then
  attrs="ukar.workspace_id=$ws"
  card=$(curl -s -m 3 -X POST "$CORE/tools/kanban.card-list" \
    -H 'Content-Type: application/json' -H "X-Ukar-Workspace: $ws" \
    -d '{"status":"doing"}' 2>/dev/null \
    | python3 -c "import sys,json
try:
    d = json.load(sys.stdin); cs = d.get('cards') or []
    print(cs[0]['id'] if cs else '')
except Exception: print('')" 2>/dev/null || true)
  [ -n "$card" ] && attrs="$attrs,ukar.card_id=$card"
  # Don't clobber an explicit attribution already provided by the caller.
  export OTEL_RESOURCE_ATTRIBUTES="${OTEL_RESOURCE_ATTRIBUTES:-$attrs}"
fi

exec claude "$@"
