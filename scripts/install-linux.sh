#!/usr/bin/env bash
# UKAR Linux installer — installs runtime dependencies and registers MCP servers.
# Supports: Debian/Ubuntu (apt), RHEL/Fedora (dnf), Arch (pacman).
#
# Zero-touch: pass --yes (or UKAR_ASSUME_YES=1) to install everything without
# prompts. CLI config target via --cli claude|opencode|cursor|both|all (default
# both — Claude Code + opencode, unchanged; "all" adds Cursor, see register_clis()).
# TLA+ model checking uses the tlc-rs binary (formal-spec.tlc-run). The installer
# only checks for it and prints how to install it.
#
# Usage: bash scripts/install-linux.sh [--ukar-dir <path>] [--workspace-id <id>]
#                                      [--yes] [--cli claude|opencode|cursor|both|all]
set -euo pipefail

UKAR_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORKSPACE_ID="${UKAR_WORKSPACE_ID:-default}"
ASSUME_YES="${UKAR_ASSUME_YES:-0}"
CLI_TARGET="${UKAR_CLI_TARGET:-both}"
AI_PROVIDER="${UKAR_AI_PROVIDER:-auto}"

# MCP servers → ~/.claude.json (global config); hooks/statusline → settings.json.
CLAUDE_GLOBAL="${HOME}/.claude.json"
CLAUDE_SETTINGS="${HOME}/.claude/settings.json"
OPENCODE_CONFIG="${XDG_CONFIG_HOME:-${HOME}/.config}/opencode/opencode.json"
# Cursor IDE (CD-INSTALLER-CURSOR-GOVERNANCE-PARITY): global mcp.json, same
# {command,args,env} stdio shape as CLAUDE_GLOBAL — no hooks/governance
# equivalent registered yet (see register_cursor()'s comment).
CURSOR_CONFIG="${HOME}/.cursor/mcp.json"
PKG_MGR=""

log()  { printf '\033[0;34m[ukar]\033[0m %s\n' "$*"; }
ok()   { printf '\033[0;32m[ok]\033[0m %s\n' "$*"; }
warn() { printf '\033[0;33m[warn]\033[0m %s\n' "$*"; }
die()  { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; exit 1; }

# Shared PostgreSQL bootstrap; it sits next to this script in the repo and in the package.
PGB_LIB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/pg-bootstrap.sh"
[[ -f "${PGB_LIB}" ]] || die "missing ${PGB_LIB}: the installer package is incomplete"
# shellcheck source=lib/pg-bootstrap.sh
source "${PGB_LIB}"
AIP_LIB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/ai-provider.sh"
[[ -f "${AIP_LIB}" ]] || die "missing ${AIP_LIB}: the installer package is incomplete"
# shellcheck source=lib/ai-provider.sh
source "${AIP_LIB}"

confirm() {
  if [[ "${ASSUME_YES}" == "1" ]]; then return 0; fi
  printf '[ukar] %s [y/N] ' "$1"
  local reply
  read -r reply
  [[ "${reply}" =~ ^[Yy]$ ]]
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --ukar-dir)       UKAR_DIR="$2"; shift 2 ;;
      --workspace-id)  WORKSPACE_ID="$2"; shift 2 ;;
      --cli)           CLI_TARGET="$2"; shift 2 ;;
      --ai-provider)   AI_PROVIDER="$2"; shift 2 ;;
      -y|--yes)        ASSUME_YES=1; shift ;;
      *) shift ;;
    esac
  done
  ukar_valid_ai_provider "${AI_PROVIDER}" || die "invalid --ai-provider value '${AI_PROVIDER}' — expected one of: auto, ollama, magnitude, antigravity, grok-build, grok-bot, opencode-cli, opencode-api, ollama-cloud, gemini-api, claude-cli"
  case "${CLI_TARGET}" in
    claude|opencode|cursor|both|all) ;;
    *) die "invalid --cli value '${CLI_TARGET}' — expected one of: claude, opencode, cursor, both, all" ;;
  esac
}

detect_pkg_manager() {
  if command -v apt-get &>/dev/null; then PKG_MGR="apt"
  elif command -v dnf &>/dev/null; then PKG_MGR="dnf"
  elif command -v pacman &>/dev/null; then PKG_MGR="pacman"
  else die "Unsupported distribution — install PostgreSQL 16, Node.js and Ollama manually"
  fi
  log "Package manager: ${PKG_MGR}"
}

pkg_install() {
  case "${PKG_MGR}" in
    apt)     sudo apt-get install -y "$@" ;;
    dnf)     sudo dnf install -y "$@" ;;
    pacman)  sudo pacman -S --noconfirm "$@" ;;
  esac
}

install_postgres_apt() {
  if ! command -v psql &>/dev/null; then
    log "Adding PostgreSQL PGDG repository..."
    sudo apt-get install -y curl ca-certificates gnupg lsb-release
    curl -fsSL https://www.postgresql.org/media/keys/ACCC4CF8.asc \
      | sudo gpg --dearmor -o /etc/apt/trusted.gpg.d/postgresql.gpg
    echo "deb https://apt.postgresql.org/pub/repos/apt $(lsb_release -cs)-pgdg main" \
      | sudo tee /etc/apt/sources.list.d/pgdg.list
    sudo apt-get update
    pkg_install postgresql-16 postgresql-16-pgvector
  fi
  sudo systemctl enable --now postgresql || sudo service postgresql start || true
}

install_postgres_dnf() {
  if ! command -v psql &>/dev/null; then
    sudo dnf install -y "https://download.postgresql.org/pub/repos/yum/reporpms/EL-$(rpm -E %{rhel})-x86_64/pgdg-redhat-repo-latest.noarch.rpm" || true
    sudo dnf -qy module disable postgresql || true
    pkg_install postgresql16-server postgresql16-contrib
    sudo /usr/pgsql-16/bin/postgresql-16-setup initdb || true
    sudo systemctl enable --now postgresql-16 || true
  fi
  if ! rpm -q pgvector_16 &>/dev/null; then
    pkg_install pgvector_16 || warn "pgvector_16 not installed for this RHEL version; the pgvector probe below decides"
  fi
}

install_postgres_pacman() {
  if ! command -v psql &>/dev/null; then
    pkg_install postgresql
    sudo -u postgres initdb -D /var/lib/postgres/data || true
    sudo systemctl enable --now postgresql || true
  fi
  pkg_install pgvector || warn "pgvector not installed (AUR?); the pgvector probe below decides"
}

# A pre-existing server is never given a pgvector it did not have: the shared probe in
# lib/pg-bootstrap.sh stops with the fix command for that server's major version.
install_postgres() {
  log "Installing PostgreSQL + pgvector..."
  case "${PKG_MGR}" in
    apt)    install_postgres_apt ;;
    dnf)    install_postgres_dnf ;;
    pacman) install_postgres_pacman ;;
  esac
  pgb_use_linux "${PKG_MGR}"
  pgb_bootstrap "${UKAR_DIR}/bin/ukar-migrate"
}

install_ollama() {
  if command -v ollama &>/dev/null; then
    ok "Ollama already installed"
  else
    warn "Ollama is required for AI inference (RAG, reasoning, intent) — ~500 MB."
    if ! confirm "Install Ollama now (official install.sh)?"; then
      warn "Skipping Ollama — UKAR AI features will be unavailable."
      warn "Install manually: https://ollama.com → then pull the canonical models."
      return
    fi
    log "Installing Ollama..."
    curl -fsSL https://ollama.ai/install.sh | sh
  fi

  systemctl enable --now ollama 2>/dev/null || (ollama serve &>/tmp/ollama.log & sleep 2) || true

  warn "Canonical models: embeddinggemma (~500 MB), gpt-oss:20b (~12 GB), llama3.2 (~2 GB)."
  if ! confirm "Pull canonical models now?"; then
    warn "Skipping model pull — run: ollama pull embeddinggemma && ollama pull gpt-oss:20b && ollama pull llama3.2"
    return
  fi
  log "Pulling canonical models (this may take several minutes)..."
  ollama pull embeddinggemma || warn "Failed to pull embeddinggemma"
  ollama pull gpt-oss:20b    || warn "Failed to pull gpt-oss:20b"
  ollama pull llama3.2       || warn "Failed to pull llama3.2"
  ok "Ollama models ready"
}

install_nodejs() {
  if command -v node &>/dev/null; then
    ok "Node.js $(node --version) already installed"
    return
  fi
  log "Installing Node.js LTS..."
  case "${PKG_MGR}" in
    apt)
      curl -fsSL https://deb.nodesource.com/setup_lts.x | sudo -E bash -
      pkg_install nodejs
      ;;
    dnf)
      curl -fsSL https://rpm.nodesource.com/setup_lts.x | sudo bash -
      pkg_install nodejs
      ;;
    pacman)
      pkg_install nodejs npm
      ;;
  esac
  ok "Node.js $(node --version)"
}

# ensure_tla reports whether tlc-rs (the TLA+ model checker) is installed. It installs nothing.
ensure_tla() {
  if command -v tlc-rs &>/dev/null || [[ -n "${UKAR_TLC_RS_BIN:-}" && -x "${UKAR_TLC_RS_BIN}" ]]; then
    ok "tlc-rs present — TLA+ checking via formal-spec.tlc-run (ukar-core needs 0.3.0 or later)"
  else
    warn "tlc-rs not found — TLA+ model checking is unavailable. Install 0.3.0 or later: brew install samuraisatoshi/tap/tlc-rs (Homebrew on Linux), or set UKAR_TLC_RS_BIN"
  fi
}

render_mcp_block() {
  local template="${UKAR_DIR}/config/mcp.json.template"
  [[ -f "${template}" ]] || { warn "MCP template not found at ${template}"; return 1; }
  command -v node &>/dev/null || { warn "node not in PATH — skipping MCP registration"; return 1; }
  node - "${UKAR_DIR}" "${WORKSPACE_ID}" "${template}" <<'NODEEOF'
const fs = require('fs');
const [,, ukarDir, wsId, tpl] = process.argv;
process.stdout.write(
  fs.readFileSync(tpl, 'utf8')
    .replace(/\{\{UKAR_DIR\}\}/g, ukarDir)
    .replace(/\{\{WORKSPACE_ID\}\}/g, wsId),
);
NODEEOF
}

register_claude() {
  local block="$1"
  node - "${block}" "${CLAUDE_GLOBAL}" <<'NODEEOF'
const fs = require('fs');
const [,, mcp, dest] = process.argv;
const parsed = JSON.parse(mcp);
let existing = {};
if (fs.existsSync(dest)) { try { existing = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
existing.mcpServers = { ...(existing.mcpServers || {}), ...parsed.mcpServers };
fs.writeFileSync(dest, JSON.stringify(existing, null, 2));
NODEEOF
  ok "Claude Code config updated (${CLAUDE_GLOBAL})"
}

register_cursor() {
  local block="$1"
  mkdir -p "$(dirname "${CURSOR_CONFIG}")"
  node - "${block}" "${CURSOR_CONFIG}" <<'NODEEOF'
const fs = require('fs');
const [,, mcp, dest] = process.argv;
const parsed = JSON.parse(mcp);
let existing = {};
if (fs.existsSync(dest)) { try { existing = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
existing.mcpServers = { ...(existing.mcpServers || {}), ...parsed.mcpServers };
fs.writeFileSync(dest, JSON.stringify(existing, null, 2));
NODEEOF
  ok "Cursor config updated (${CURSOR_CONFIG})"
}

register_opencode() {
  local block="$1"
  mkdir -p "$(dirname "${OPENCODE_CONFIG}")"
  node - "${block}" "${OPENCODE_CONFIG}" <<'NODEEOF'
const fs = require('fs');
const [,, mcp, dest] = process.argv;
const parsed = JSON.parse(mcp);
let cfg = {};
if (fs.existsSync(dest)) { try { cfg = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
cfg['$schema'] = cfg['$schema'] || 'https://opencode.ai/config.json';
cfg.mcp = cfg.mcp || {};
for (const [name, s] of Object.entries(parsed.mcpServers || {})) {
  const command = [s.command, ...((s.args) || [])];
  const entry = { type: 'local', command, enabled: true };
  if (s.env && Object.keys(s.env).length) entry.environment = s.env;
  cfg.mcp[name] = entry;
}
fs.writeFileSync(dest, JSON.stringify(cfg, null, 2));
NODEEOF
  ok "opencode config updated (${OPENCODE_CONFIG})"
}

# register_opencode_plugin symlinks the UKAR governance plugin into OpenCode's
# global plugin dir and persists UKAR_CORE_REPO=UKAR_DIR in the user's shell
# profile, so .opencode/plugins/ukar.ts can resolve scripts/lib/* from ANY
# project directory, not just this checkout (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY,
# mirrors the manual install documented in .opencode/plugins/ukar.ts's header).
# Symlink (not a copy, CD-OPENCODE-PLUGIN-INSTALL-DOCS-SYMLINK): macOS/Linux
# support symlinks with no elevated privilege, so any future `git pull` in
# this checkout — a governance fix to the plugin itself, say — takes effect
# on next OpenCode session restart, with no need to re-run this installer.
# Windows keeps a plain copy (see install.ps1) since symlinks there require
# admin/Developer Mode — worse installer UX than a copy that needs a rerun.
register_opencode_plugin() {
  local plugin_src="${UKAR_DIR}/.opencode/plugins/ukar.ts"
  [[ -f "${plugin_src}" ]] || { warn "opencode plugin not in package — skipping governance plugin registration"; return 0; }
  local plugin_dir="${XDG_CONFIG_HOME:-${HOME}/.config}/opencode/plugins"
  mkdir -p "${plugin_dir}"
  ln -sf "${plugin_src}" "${plugin_dir}/ukar.ts"
  ok "OpenCode governance plugin symlinked (${plugin_dir}/ukar.ts -> ${plugin_src})"

  local profile="${HOME}/.bashrc"
  local begin_marker="# UKAR_CORE_REPO managed by UKAR installer begin"
  local end_marker="# UKAR_CORE_REPO managed by UKAR installer end"
  touch "${profile}"
  if grep -qF "${begin_marker}" "${profile}"; then
    local tmp; tmp="$(mktemp)"
    sed "/${begin_marker}/,/${end_marker}/d" "${profile}" > "${tmp}" && mv "${tmp}" "${profile}"
  fi
  {
    echo ""
    echo "${begin_marker}"
    echo "export UKAR_CORE_REPO=\"${UKAR_DIR}\""
    echo "${end_marker}"
  } >> "${profile}"
  ok "UKAR_CORE_REPO persisted in ${profile} (restart the shell, or 'source ${profile}', to pick it up)"
}

register_claude_hooks() {
  command -v node &>/dev/null || { warn "node not in PATH — skipping Claude hooks registration"; return 0; }
  mkdir -p "$(dirname "${CLAUDE_SETTINGS}")"
  node - "${UKAR_DIR}" "${CLAUDE_SETTINGS}" <<'NODEEOF'
const fs = require('fs');
const [,, ukarDir, dest] = process.argv;
let cfg = {};
if (fs.existsSync(dest)) { try { cfg = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
cfg.hooks = cfg.hooks || {};

for (const ev of ['PreToolUse', 'PostToolUse', 'SessionStart', 'PreCompact', 'SessionEnd']) {
  cfg.hooks[ev] = (cfg.hooks[ev] || []).filter(h => !h._ukar);
}

// Register only hooks whose script actually exists — never leave a dangling
// reference in settings.json (v0.4.0 packages shipped without these files).
const H = `${ukarDir}/scripts/hooks`;
const reg = (event, matcher, script, async) => {
  if (!fs.existsSync(script)) { console.error(`[warn] hook ausente no pacote, pulado: ${script}`); return; }
  const inner = { type: 'command', command: `node ${script}` };
  if (async) inner.async = true;
  (cfg.hooks[event] = cfg.hooks[event] || []).push({ _ukar: true, matcher, hooks: [inner] });
};
reg('PreToolUse',  'mcp__ukar-code__file_read', `${H}/pretooluse-file-read-rag-hint.js`, false);
reg('PostToolUse', 'Bash',                     `${H}/rag-sync.js`, true);
// A2A (EP-123): a2a-stop on SessionEnd, NEVER Stop (CD-A2A-STOP-SESSIONEND).
reg('SessionStart', '',  `${H}/a2a-session.js`, true);
reg('PreCompact',   '',  `${H}/ukar-precompact.js`, false);
reg('PreToolUse',   '*', `${H}/a2a-receive.js`, false);
reg('SessionEnd',   '',  `${H}/a2a-stop.js`, false);
// Governance guardrails (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY) — blanket
// matcher, same as a2a-receive.js above: each internal policy in
// scripts/lib/ukar-policy.js filters by toolName itself.
reg('PreToolUse',   '*', `${H}/guardrails.js`, false);

fs.writeFileSync(dest, JSON.stringify(cfg, null, 2));
NODEEOF
  ok "Claude Code hooks registered (${CLAUDE_SETTINGS})"
}

register_statusline() {
  command -v node &>/dev/null || { warn "node not in PATH — skipping statusline registration"; return 0; }
  local script_src="${UKAR_DIR}/scripts/statusline-command.sh"
  # Optional step: skip (never abort — set -e) when the script isn't packaged
  # or jq (a hard runtime dependency of the statusline) is unavailable.
  [[ -f "${script_src}" ]] || { warn "statusline-command.sh not in package — skipping statusline"; return 0; }
  command -v jq &>/dev/null || { warn "jq not found — skipping statusline (install jq, then re-run)"; return 0; }
  local script_dst="${HOME}/.claude/statusline-command.sh"
  mkdir -p "$(dirname "${CLAUDE_SETTINGS}")"
  cp "${script_src}" "${script_dst}"
  chmod +x "${script_dst}"
  node - "${script_dst}" "${CLAUDE_SETTINGS}" <<'NODEEOF'
const fs = require('fs');
const [,, scriptPath, dest] = process.argv;
let cfg = {};
if (fs.existsSync(dest)) { try { cfg = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
cfg.statusLine = { _ukar: true, type: 'command', command: `bash ${scriptPath}` };
fs.writeFileSync(dest, JSON.stringify(cfg, null, 2));
NODEEOF
  ok "Claude Code statusline registered (${CLAUDE_SETTINGS})"
}

register_clis() {
  local block
  block="$(render_mcp_block)" || return 0
  case "${CLI_TARGET}" in
    claude)   register_claude "${block}"; register_claude_hooks; register_statusline ;;
    opencode) register_opencode "${block}"; register_opencode_plugin ;;
    cursor)   register_cursor "${block}" ;;
    all)      register_claude "${block}"; register_claude_hooks; register_statusline; register_opencode "${block}"; register_opencode_plugin; register_cursor "${block}" ;;
    both|*)   register_claude "${block}"; register_claude_hooks; register_statusline; register_opencode "${block}"; register_opencode_plugin ;;
  esac
}

install_git_hooks() {
  if [[ -d "${UKAR_DIR}/.git" ]]; then
    git -C "${UKAR_DIR}" config core.hooksPath scripts/hooks
    ok "Git hooks configured"
  fi
}

main() {
  parse_args "$@"
  log "UKAR installer — Linux"
  log "UKAR_DIR: ${UKAR_DIR}"
  log "WORKSPACE_ID: ${WORKSPACE_ID}"
  [[ "${ASSUME_YES}" == "1" ]] && log "Unattended mode (zero-touch)"
  log "CLI config target: ${CLI_TARGET}"

  detect_pkg_manager
  if [[ "${UKAR_DB_PROVIDER:-local}" != "local" && -n "${UKAR_DB_PROVIDER:-}" ]] || [[ "${UKAR_SKIP_LOCAL_PG:-0}" == "1" ]]; then
    ok "Skipping local PostgreSQL (BYO remote DB: ${UKAR_DB_PROVIDER:-custom})"
  else
    install_postgres
  fi
  if ukar_select_ai_provider; then
    install_ollama
  fi
  install_nodejs
  ensure_tla
  register_clis
  install_git_hooks

  ok "UKAR install complete"
  log "Start UKAR: ${UKAR_DIR}/scripts/start-ukar.sh"
}

# UKAR_INSTALLER_SOURCE_ONLY=1 lets scripts/verify-installer-pg-linux.sh source the functions.
if [[ "${UKAR_INSTALLER_SOURCE_ONLY:-0}" != "1" ]]; then main "$@"; fi
