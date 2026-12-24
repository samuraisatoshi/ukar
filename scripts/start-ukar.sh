#!/usr/bin/env bash
# start-ukar.sh — starts ukar-core with all required environment variables.
# Run from the project root: ./scripts/start-ukar.sh

set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# ── Load ~/.ukar/env (written by ukar-install; existing env vars win) ──────────
if [[ -f "${HOME}/.ukar/env" ]]; then
  while IFS='=' read -r key value; do
    [[ -z "${key}" || "${key}" == \#* ]] && continue
    # An old install wrote a fixed workspace here; it is ignored (CD-WORKSPACE-GLOBAL-PIN).
    [[ "${key}" == "UKAR_WORKSPACE_ID" ]] && continue
    [[ -z "${!key:-}" ]] && export "${key}=${value}"
  done < "${HOME}/.ukar/env"
fi

# ── Required env vars ─────────────────────────────────────────────────────────
export UKAR_PG_DSN="${UKAR_PG_DSN:-postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable}"
# No UKAR_WORKSPACE_ID default (CD-WORKSPACE-GLOBAL-PIN): each session sends the
# workspace of its own start folder; a global default mixes the data of projects.
export VAULT_BASE_PATH="${VAULT_BASE_PATH:-$PROJECT_ROOT/obsidian-vault}"
export HANDOFF_BASE_PATH="${HANDOFF_BASE_PATH:-$PROJECT_ROOT/.ukar/handoffs}"
export GRADLE_BASE_PATH="${GRADLE_BASE_PATH:-$PROJECT_ROOT/.ukar/gradle}"

export FILE_BASE_PATH="${FILE_BASE_PATH:-$PROJECT_ROOT}"
# CD-959: align analyzeBase with FILE_BASE_PATH so domainmap.analyze accepts
# paths from any workspace whose root is under FILE_BASE_PATH, not just cwd.
export UKAR_ANALYZE_BASE="${UKAR_ANALYZE_BASE:-$FILE_BASE_PATH}"
export OLLAMA_URL="${OLLAMA_URL:-http://localhost:11434}"

# Ollama model tiers — ~/.ukar/env above is the source of truth (existing wins).
# Fallback: if an ollama.cloud credential exists, default generation to cloud so
# the local llama runner never loads the heavy models on constrained hardware.
# No credential ⇒ unset ⇒ ukar-core local defaults (a "-cloud" model errors
# without the credential). Embeddings stay local (CD-INSTALL-OLLAMA-TIER-CONFIG).
if [[ -f "${UKAR_OLLAMA_CLOUD_FILE:-$PROJECT_ROOT/ollama.cloud}" ]]; then
  export OLLAMA_SIMPLE_MODEL="${OLLAMA_SIMPLE_MODEL:-gpt-oss:20b-cloud}"
  export OLLAMA_REASONING_MODEL="${OLLAMA_REASONING_MODEL:-gpt-oss:120b-cloud}"
  export OLLAMA_DEDUP_TRIAGE_MODEL="${OLLAMA_DEDUP_TRIAGE_MODEL:-gpt-oss:20b-cloud}"
fi
export UKAR_AGENTS_PATH="${UKAR_AGENTS_PATH:-$PROJECT_ROOT/ukar-agents.yaml}"
export WORKTREE_BASE_PATH="${WORKTREE_BASE_PATH:-$PROJECT_ROOT/.claude/worktrees}"
export REPO_ROOT="${REPO_ROOT:-$PROJECT_ROOT}"
export UKAR_ORACLE_GUIDES_PATH="${UKAR_ORACLE_GUIDES_PATH:-$PROJECT_ROOT/docs/oracle-guides}"


# ── Optional ──────────────────────────────────────────────────────────────────
# export UKAR_API_TOKEN="your-token"   # required for non-loopback bind
export UKAR_ADDR="${UKAR_ADDR:-127.0.0.1:6583}"

# Extract port from UKAR_ADDR (e.g. "127.0.0.1:6583" → "6583")
UKAR_PORT="${UKAR_ADDR##*:}"

# ── Resolve binary ────────────────────────────────────────────────────────────
# Order: dev checkout → dist/ukar-core (rebuild-if-stale, -mod=mod); else PATH (package install).
_resolve_binary() {
  local LOCAL="$PROJECT_ROOT/dist/ukar-core"
  # Dev checkout (Go toolchain + go.mod present): prefer the local source build
  # with rebuild-if-stale, so the canonical -mod=mod binary is used — never a
  # possibly-stale package install in PATH. The post-commit hook and dev/run.sh
  # also build with -mod=mod; this keeps the auto-start hook consistent (CD-766).
  if command -v go &>/dev/null && [[ -f "$PROJECT_ROOT/go.mod" ]]; then
    if [[ ! -x "$LOCAL" ]] || \
       find "$PROJECT_ROOT/cmd" "$PROJECT_ROOT/internal" -name "*.go" -newer "$LOCAL" -print -quit 2>/dev/null | grep -q .; then
      echo "Building ukar-core (-mod=mod)..." >&2
      # vendor/ may be stale → -mod=mod is the canonical build mode (CD-671).
      if ! (cd "$PROJECT_ROOT" && go build -mod=mod -trimpath -ldflags="-s -w" -o "$LOCAL" ./cmd/ukar-core/...) >&2; then
        echo "FATAL: ukar-core build failed — refusing to run a stale binary." >&2
        exit 1
      fi
    fi
    echo "$LOCAL"
    return
  fi
  # Installed package layout (unpacked distribution: bin/ukar-core next to scripts/).
  if [[ -x "$PROJECT_ROOT/bin/ukar-core" ]]; then
    echo "$PROJECT_ROOT/bin/ukar-core"
    return
  fi
  # Installed package (no Go toolchain / no source checkout).
  if command -v ukar-core &>/dev/null; then
    echo "$(command -v ukar-core)"
    return
  fi
  if [[ -x "$LOCAL" ]]; then
    echo "$LOCAL"
    return
  fi
  echo "FATAL: ukar-core binary not found and Go toolchain unavailable." >&2
  echo "  Install via Homebrew/winget, or install Go and run: make build" >&2
  exit 1
}

BINARY="$(_resolve_binary)"

# ── Optional dependency warnings ─────────────────────────────────────────────
command -v tla &>/dev/null || echo "  [warn] tla not found — formal-spec model checking unavailable (run: bash scripts/bootstrap.sh)"

echo "Starting ukar-core..."
echo "  binary    : $BINARY"
echo "  workspace : ${UKAR_WORKSPACE_ID:-each session uses its start folder}"
echo "  addr      : $UKAR_ADDR"
echo "  vault     : $VAULT_BASE_PATH"
echo "  pg        : ${UKAR_PG_DSN//:*@/://***@}"

# ── Ensure single-instance: kill any existing process on the same port ────────
# Prevents two ukar-core processes from running with separate in-memory rosters,
# which caused MCP tools and HTTP curl to see different A2A roster state (CD-942).
_EXISTING_PIDS=$(lsof -ti :"$UKAR_PORT" 2>/dev/null || true)
if [[ -n "$_EXISTING_PIDS" ]]; then
  echo "  Stopping existing ukar-core on :$UKAR_PORT (PID: $_EXISTING_PIDS)..."
  echo "$_EXISTING_PIDS" | xargs kill 2>/dev/null || true
  sleep 0.3
fi

# ── Auto-bootstrap (best-effort, non-blocking) ────────────────────────────────
# Global commands (.ukar/commands/global/*.md → ~/.claude/commands/ +
# ~/.config/opencode/commands/) and other one-time setup steps only run when
# POST /tools/bootstrap is called explicitly — never automatically at process
# start. Poll health in a detached background job and call it once the server
# answers, so every machine picks up global-command updates on every start
# without a manual MCP call. Logged, never blocks or fails this script.
(
  for _i in $(seq 1 40); do
    if curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${UKAR_PORT}/health" 2>/dev/null | grep -q 200; then
      curl -s -X POST "http://127.0.0.1:${UKAR_PORT}/tools/bootstrap" \
        -H 'Content-Type: application/json' -d '{}' > /tmp/ukar-bootstrap.log 2>&1
      break
    fi
    sleep 0.5
  done
) &
disown 2>/dev/null || true

if [[ "${1:-}" == "--daemon" ]]; then

  nohup "$BINARY" > /tmp/ukar-core.log 2>&1 &
  UKAR_PID=$!
  echo "ukar-core PID: $UKAR_PID (logs: /tmp/ukar-core.log)"
  for i in $(seq 1 20); do
    sleep 0.5
    lsof -ti :"$UKAR_PORT" >/dev/null 2>&1 && echo "ukar-core ready on :$UKAR_PORT" && exit 0
  done
  echo "WARNING: ukar-core did not start in 10s — check /tmp/ukar-core.log"
else
  exec "$BINARY"
fi
