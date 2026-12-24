#!/usr/bin/env bash
# scripts/hooks/post-commit.sh
# Auto-rebuild and restart ukar-core when Go source or guardrails.js changed.
# Installed via: ln -sf ../../scripts/hooks/post-commit.sh .git/hooks/post-commit

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || exit 0

# Inspect changed files in this commit
CHANGED=$(git show --name-only --format="" HEAD 2>/dev/null || true)
if ! echo "${CHANGED}" | grep -qE '\.(go)$|guardrails\.js$'; then
  exit 0  # silent skip — no relevant changes
fi

BINARY="${REPO_ROOT}/dist/ukar-core"

printf '[ukar] rebuilding ukar-core...\n'
# -mod=mod: o vendor/ local pode estar stale; o build canônico é module-mode (CD-671).
if ! (cd "${REPO_ROOT}" && go build -mod=mod -trimpath -o "${BINARY}" ./cmd/ukar-core/... 2>&1); then
  printf '[ukar] build FAILED — previous binary still running\n' >&2
  exit 0  # never block the commit
fi
printf '[ukar] build OK\n'

# CD-750: REBUILD-ONLY — nunca reinicia o ukar-core aqui.
# ukar-core é um singleton compartilhado entre TODAS as sessões desta máquina:
# reiniciá-lo no post-commit derrubava todas elas, e o run.sh lançado em background
# ficava no process-group do chamador (git commit / Bash tool do agente), morto por
# SIGKILL ao fim do comando (exit 137) — matava o ukar-core sem re-bindar → offline.
# O restart/deploy local passa a ser interação deliberada e autorizada.
UKAR_PORT="${UKAR_ADDR:-127.0.0.1:6583}"
UKAR_PORT="${UKAR_PORT##*:}"
if lsof -ti :"${UKAR_PORT}" >/dev/null 2>&1; then
  printf '[ukar] binary atualizado — ukar-core EM EXECUÇÃO segue com o código ANTIGO.\n'
  printf '[ukar] para aplicar o novo código: reinicie deliberadamente (./dev/run.sh) num momento seguro — isso interrompe as sessões ativas.\n'
else
  printf '[ukar] binary atualizado — inicie com ./dev/run.sh quando quiser.\n'
fi

# CD-842: vault delta reindex — reindex only changed .md files (non-blocking, async).
VAULT_CHANGED=$(git show --name-only --diff-filter=AM --format="" HEAD 2>/dev/null \
  | grep '^obsidian-vault/.*\.md$' || true)
if [ -n "${VAULT_CHANGED}" ]; then
  VAULT_FILES=$(echo "${VAULT_CHANGED}" \
    | sed 's|^obsidian-vault/||' \
    | tr '\n' ',' | sed 's/,$//')
  COUNT=$(echo "${VAULT_CHANGED}" | wc -l | tr -d ' ')
  printf '[ukar] vault delta reindex: %s file(s)...\n' "${COUNT}"
  (cd "${REPO_ROOT}" && \
    go run -mod=mod ./scripts/vault-index/ --root . --files "${VAULT_FILES}" 2>&1 \
    | sed 's/^/[ukar-vault] /' || \
    printf '[ukar] vault reindex failed (non-blocking)\n' >&2) &
fi

# CD-862: infra files delta reindex — reindex changed infra files via RAG (non-blocking, async).
INFRA_CHANGED=$(git show --name-only --diff-filter=AM --format="" HEAD 2>/dev/null \
  | grep -E '\.(sh|bash|tf|tfvars|yaml|yml|json|toml)$|Dockerfile($|\.)' || true)
if [ -n "${INFRA_CHANGED}" ] && command -v node &>/dev/null; then
  COUNT=$(echo "${INFRA_CHANGED}" | wc -l | tr -d ' ')
  printf '[ukar] infra delta reindex: %s file(s)...\n' "${COUNT}"
  (echo "${INFRA_CHANGED}" | node "${REPO_ROOT}/scripts/hooks/infra-reindex.js" "${REPO_ROOT}" 2>&1 \
    | sed 's/^/[ukar-infra] /' || \
    printf '[ukar] infra reindex failed (non-blocking)\n' >&2) &
fi

# CD-GRAPHIFY-005: domainmap auto-analyze — update domain map when source code changes.
SRC_CHANGED=$(git show --name-only --diff-filter=AM --format="" HEAD 2>/dev/null \
  | grep -E '\.(go|py|ts|tsx|kt|kts|swift|c|cc|cpp|cs|rs|dart)$' || true)
if [ -n "${SRC_CHANGED}" ] && command -v node &>/dev/null; then
  SHORT_SHA=$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")
  LOG_FILE="/tmp/ukar-analyze-${SHORT_SHA}.log"
  COUNT=$(echo "${SRC_CHANGED}" | wc -l | tr -d ' ')
  printf '[ukar] domainmap analyze: %s source file(s) changed → background (log: %s)\n' "${COUNT}" "${LOG_FILE}"
  node "${REPO_ROOT}/scripts/hooks/async-analyze.js" "${REPO_ROOT}" >"${LOG_FILE}" 2>&1 &
fi

# CD-ORACLE-STALENESS-WATCH (EP-106 Wave 4): a tool handler's route file
# changed — mark the oracle guides documenting it as needs_review (best-effort,
# non-blocking; never fails the commit). Scoped to internal/infra/httpapi/**,
# the same tree GroundingCollector/oracle-stale-mark scan for HandleFunc route
# literals.
HANDLER_CHANGED=$(git show --name-only --diff-filter=AM --format="" HEAD 2>/dev/null \
  | grep -E '^internal/infra/httpapi/.*\.go$' || true)
if [ -n "${HANDLER_CHANGED}" ]; then
  HANDLER_FILES=$(echo "${HANDLER_CHANGED}" | tr '\n' ',' | sed 's/,$//')
  COMMIT_SHA=$(git rev-parse HEAD 2>/dev/null || echo "unknown")
  printf '[ukar] oracle-stale-mark: checking %s handler file(s) for stale guides...\n' "$(echo "${HANDLER_CHANGED}" | wc -l | tr -d ' ')"
  (cd "${REPO_ROOT}" && \
    go run -mod=mod ./scripts/oracle-stale-mark --files "${HANDLER_FILES}" --commit "${COMMIT_SHA}" 2>&1 \
    | sed 's/^/[ukar-stale] /' || \
    printf '[ukar] oracle-stale-mark failed (non-blocking)\n' >&2) &
fi
