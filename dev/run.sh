#!/usr/bin/env bash
# dev/run.sh — start ukar-core with all required env vars for local development.
# Run from the repo root: ./dev/run.sh
# Override any var by exporting it before running, e.g.:
#   UKAR_ADDR=0.0.0.0:6583 UKAR_API_TOKEN=mytoken ./dev/run.sh
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BINARY="${REPO_ROOT}/dist/ukar-core"

# ── Load ~/.ukar/env (written by ukar-install/setup; existing env wins) ──────────
# Same per-machine source of truth and precedence as scripts/start-ukar.sh and
# install-service.js, so dev, daemon and the OS service all honour one config.
if [[ -f "${HOME}/.ukar/env" ]]; then
  while IFS='=' read -r _k _v; do
    [[ -z "${_k}" || "${_k}" == \#* ]] && continue
    [[ "${_k}" == "UKAR_WORKSPACE_ID" ]] && continue  # old fixed pin (CD-WORKSPACE-GLOBAL-PIN)
    [[ -z "${!_k:-}" ]] && export "${_k}=${_v}"
  done < "${HOME}/.ukar/env"
fi

# ── auto-build if binary is missing or stale ──────────────────────────────────

needs_build() {
  [[ ! -f "${BINARY}" ]] && return 0
  # stale if any Go source or ukar-web/dist is newer than the binary
  find "${REPO_ROOT}" \
    \( -path "${REPO_ROOT}/dist" -o -path "${REPO_ROOT}/ukar-web/node_modules" -o -name "*.git" \) -prune \
    -o \( -name "*.go" -o -name "*.html" -o -name "*.css" -o -name "*.js" -o -path "${REPO_ROOT}/ukar-web/dist/*" \) \
    -newer "${BINARY}" -print -quit 2>/dev/null | grep -q .
}

if needs_build; then
  echo "→ Building ukar-core (binary missing or stale)..."
  if [[ ! -d "${REPO_ROOT}/ukar-web/dist" ]] || \
     find "${REPO_ROOT}/ukar-web/src" -newer "${REPO_ROOT}/ukar-web/dist/index.html" -quit 2>/dev/null | grep -q .; then
    echo "  → Building ukar-web SPA..."
    (cd "${REPO_ROOT}/ukar-web" && npm run build --silent)
  fi
  (cd "${REPO_ROOT}" && go build -mod=mod -trimpath -o "${BINARY}" ./cmd/ukar-core/...)
  # Build the ukar-cli companion binary alongside the core (EP-116).
  (cd "${REPO_ROOT}" && go build -mod=mod -trimpath -o "${REPO_ROOT}/dist/ukar-cli" ./cmd/ukar-cli/...)
  echo "  ✓ Build complete"
fi

# Postgres connectivity check
UKAR_PG_DSN="${UKAR_PG_DSN:-postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable}"
PG_HOST=$(echo "${UKAR_PG_DSN}" | sed -E 's|.*@([^:/]+).*|\1|')
PG_PORT=$(echo "${UKAR_PG_DSN}" | sed -E 's|.*:([0-9]+)/.*|\1|')
if ! nc -z "${PG_HOST}" "${PG_PORT}" 2>/dev/null; then
  echo "ERROR: Postgres not reachable at ${PG_HOST}:${PG_PORT}. Run 'make db-up' first." >&2
  exit 1
fi

# Ollama connectivity check
OLLAMA_URL="${OLLAMA_URL:-http://localhost:11434}"
OLLAMA_HOST=$(echo "${OLLAMA_URL}" | sed -E 's|https?://([^:/]+).*|\1|')
OLLAMA_PORT=$(echo "${OLLAMA_URL}" | sed -E 's|.*:([0-9]+).*|\1|')
if ! nc -z "${OLLAMA_HOST}" "${OLLAMA_PORT}" 2>/dev/null; then
  echo "ERROR: Ollama not reachable at ${OLLAMA_URL}. Start it with 'ollama serve'." >&2
  exit 1
fi

# ── defaults ──────────────────────────────────────────────────────────────────

export UKAR_ADDR="${UKAR_ADDR:-127.0.0.1:6583}"

# Token required only for non-loopback; loopback = dev mode (no auth needed)
if [[ "${UKAR_ADDR}" != 127.0.0.1* && "${UKAR_ADDR}" != localhost* ]]; then
  export UKAR_API_TOKEN="${UKAR_API_TOKEN:-dev-local-token}"
else
  export UKAR_API_TOKEN="${UKAR_API_TOKEN:-}"
fi

export UKAR_PG_DSN
export OLLAMA_URL

# ── Ollama model tiers ────────────────────────────────────────────────────────
# Source of truth is ~/.ukar/env (loaded above), set per machine by the setup
# wizard. Fallback: if an ollama.cloud credential exists next to the repo,
# default the generation tiers to cloud so the local llama runner never loads the
# heavy models (it starves Claude Code on constrained hardware). Without the
# credential, leave them unset → ukar-core's local defaults (a "-cloud" model
# errors with no credential, so cloud must stay opt-in per machine). Embeddings
# stay local (Ollama Cloud has no embedding model). On a cloud usage-limit
# cooldown these fall back to ollama.cloud's small FALLBACK_MODEL, never a 20B+
# local load. Override by exporting any var or setting it in ~/.ukar/env.
if [[ -f "${UKAR_OLLAMA_CLOUD_FILE:-${REPO_ROOT}/ollama.cloud}" ]]; then
  export OLLAMA_SIMPLE_MODEL="${OLLAMA_SIMPLE_MODEL:-gpt-oss:20b-cloud}"
  export OLLAMA_REASONING_MODEL="${OLLAMA_REASONING_MODEL:-gpt-oss:120b-cloud}"
  export OLLAMA_DEDUP_TRIAGE_MODEL="${OLLAMA_DEDUP_TRIAGE_MODEL:-gpt-oss:20b-cloud}"
fi

export VAULT_BASE_PATH="${VAULT_BASE_PATH:-${REPO_ROOT}/obsidian-vault}"
export HANDOFF_BASE_PATH="${HANDOFF_BASE_PATH:-${REPO_ROOT}/.ukar/handoffs}"
export GRADLE_BASE_PATH="${GRADLE_BASE_PATH:-${REPO_ROOT}}"
export FILE_BASE_PATH="${FILE_BASE_PATH:-$(dirname "$(dirname "${REPO_ROOT}")")}"
export UKAR_ANALYZE_BASE="${UKAR_ANALYZE_BASE:-${FILE_BASE_PATH}}"
# No UKAR_WORKSPACE_ID default (CD-WORKSPACE-GLOBAL-PIN): see scripts/start-ukar.sh.

# Create dirs required at first run
mkdir -p "${HANDOFF_BASE_PATH}"

# ── kill any process already holding the port ─────────────────────────────────

UKAR_PORT="${UKAR_ADDR##*:}"
PIDS=$(lsof -ti :"${UKAR_PORT}" 2>/dev/null || true)
if [[ -n "${PIDS}" ]]; then
  echo "→ Killing existing process on port ${UKAR_PORT} (pid ${PIDS})..."
  echo "${PIDS}" | xargs kill -TERM 2>/dev/null || true
  sleep 0.5
  # force-kill if still alive
  PIDS=$(lsof -ti :"${UKAR_PORT}" 2>/dev/null || true)
  [[ -n "${PIDS}" ]] && echo "${PIDS}" | xargs kill -9 2>/dev/null || true
fi

# ── show accessible URLs ──────────────────────────────────────────────────────

LAN_IP=$(ipconfig getifaddr en0 2>/dev/null || ip route get 1 2>/dev/null | awk '{print $7; exit}' || true)
echo ""
echo "  ukar-core ready"
echo "  loopback : http://127.0.0.1:${UKAR_PORT}/web/"
[[ -n "${LAN_IP}" ]] && echo "  LAN      : http://${LAN_IP}:${UKAR_PORT}/web/"
echo ""

# ── Auto-bootstrap (best-effort, non-blocking) ────────────────────────────────
# Global commands (.ukar/commands/global/*.md → ~/.claude/commands/ +
# ~/.config/opencode/commands/) and other one-time setup steps only run when
# POST /tools/bootstrap is called explicitly — never automatically at process
# start. Poll health in a detached background job and call it once the server
# answers, so a plain restart via this script keeps global commands current
# without a separate manual MCP call. Logged, never blocks or fails this script.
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

# Pin the process cwd to the repo root: the binary is started from arbitrary
# shells (other sessions restart via kill-by-port), and any os.Getwd()-relative
# resolution inside the core (TS tool lister, rag syncer paths) breaks when the
# inherited cwd is another workspace (real incidents: CD-RAG-SYNCER-PATH-BUG,
# oracle.coverage-audit resolving acme-api/ukar-mcp).
cd "${REPO_ROOT}"
exec "${BINARY}"
