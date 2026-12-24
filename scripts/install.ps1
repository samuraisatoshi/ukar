#Requires -Version 5.1
<#
.SYNOPSIS
  UKAR Windows installer — installs runtime dependencies and registers MCP servers.
.DESCRIPTION
  Installs PostgreSQL 16 + pgvector, Ollama (+ canonical models) and Node.js LTS.
  Registers UKAR MCP servers for Claude Code and/or opencode. The TLA+ model checker
  (tlc-rs 0.3.0 or later) has no Windows build: set UKAR_TLC_RS_BIN to use one.

  Zero-touch: pass -Yes (or set UKAR_ASSUME_YES=1) to install everything without
  prompts. CLI config target via -Cli claude|opencode|cursor|both|all (default
  both — Claude Code + opencode, unchanged; "all" adds Cursor).
.EXAMPLE
  .\scripts\install.ps1 -Yes -Cli both
#>
[CmdletBinding()]
param(
  [string]$UkarDir = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path,
  [string]$WorkspaceId = "default",
  [switch]$Yes,
  [ValidateSet("claude", "opencode", "cursor", "both", "all")][string]$Cli = "both"
)

# PS5 compat: apply env var overrides when params were not explicitly passed (?? operator requires PS7+)
if (-not $PSBoundParameters.ContainsKey('WorkspaceId') -and $env:UKAR_WORKSPACE_ID) { $WorkspaceId = $env:UKAR_WORKSPACE_ID }
if (-not $PSBoundParameters.ContainsKey('Cli') -and $env:UKAR_CLI_TARGET) { $Cli = $env:UKAR_CLI_TARGET }

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$script:AssumeYes = $Yes.IsPresent -or ($env:UKAR_ASSUME_YES -eq "1")
# Claude Code files live under the user profile on every OS:
#   %USERPROFILE%\.claude.json          — global config (mcpServers)
#   %USERPROFILE%\.claude\settings.json — settings (hooks, statusLine)
# (%APPDATA%\Claude belongs to Claude *Desktop*, not Claude Code — v0.4.0 bug.)
$ClaudeGlobal    = Join-Path $env:USERPROFILE ".claude.json"
$ClaudeSettings  = Join-Path $env:USERPROFILE ".claude\settings.json"
$OpencodeConfig  = Join-Path $env:USERPROFILE ".config\opencode\opencode.json"
# Cursor IDE (CD-INSTALLER-CURSOR-GOVERNANCE-PARITY): global mcp.json, same
# {command,args,env} stdio shape as $ClaudeGlobal — no hooks/governance
# equivalent registered yet (see Register-Cursor's comment).
$CursorConfig    = Join-Path $env:USERPROFILE ".cursor\mcp.json"

function Write-Step  { param($Msg) Write-Host "[ukar] $Msg" -ForegroundColor Cyan }
function Write-Ok    { param($Msg) Write-Host "[ok]  $Msg" -ForegroundColor Green }
function Write-Warn  { param($Msg) Write-Host "[warn] $Msg" -ForegroundColor Yellow }
function Write-Fatal { param($Msg) Write-Error "[error] $Msg"; exit 1 }

# Confirm-Step PROMPT -> $true/$false. Unattended (-Yes / UKAR_ASSUME_YES) always yes.
function Confirm-Step {
  param([string]$Prompt)
  if ($script:AssumeYes) { return $true }
  $reply = Read-Host "[ukar] $Prompt [y/N]"
  return ($reply -match '^[Yy]$')
}

function Test-Admin {
  $id = [System.Security.Principal.WindowsIdentity]::GetCurrent()
  $principal = New-Object System.Security.Principal.WindowsPrincipal($id)
  return $principal.IsInRole([System.Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Get-PackageManager {
  if (Get-Command winget -ErrorAction SilentlyContinue) { return "winget" }
  if (Get-Command choco  -ErrorAction SilentlyContinue) { return "choco" }
  Write-Fatal "No package manager found. Install winget (App Installer) or Chocolatey, then re-run."
}

function Install-Package {
  param([string]$WingetId, [string]$ChocoId, [string]$PkgMgr)
  switch ($PkgMgr) {
    "winget" { winget install --id $WingetId --accept-package-agreements --accept-source-agreements -e }
    "choco"  { choco install $ChocoId -y }
  }
}

function Sync-Path {
  $machine = [System.Environment]::GetEnvironmentVariable("PATH", "Machine")
  $user    = [System.Environment]::GetEnvironmentVariable("PATH", "User")
  $env:PATH = "$machine;$user"
}

# Role, password, database and DSN: defined once; same values as the Go wizard and lib/pg-bootstrap.sh.
$script:PgRole = "ukar"
$script:PgPassword = "ukar"
$script:PgDb = "ukar"
$script:PgDsn = "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"

# Invoke-Psql PGBIN DB SQL -> trimmed output; a failed connection or statement is fatal.
function Invoke-Psql {
  param([string]$PgBin, [string]$Db, [string]$Sql)
  $ErrorActionPreference = "Continue"  # function-local: redirected native stderr must not terminate
  $out = & "$PgBin\psql" -X -At -v ON_ERROR_STOP=1 -U postgres -d $Db -c $Sql 2>&1
  $code = $LASTEXITCODE
  if ($code -ne 0) { Write-Fatal "psql failed (exit $code) on database '$Db': $(($out | Out-String).Trim()) (statement: $($Sql -replace "PASSWORD '[^']*'", "PASSWORD '[MASKED]'"))" }
  return ($out | Out-String).Trim()
}

function Install-Postgres {
  param([string]$PkgMgr)
  if (-not (Get-Command psql -ErrorAction SilentlyContinue)) {
    Write-Step "Installing PostgreSQL 16..."
    Install-Package "PostgreSQL.PostgreSQL.16" "postgresql16" $PkgMgr
  } else {
    Write-Ok "PostgreSQL already installed"
  }

  $pgBin = "C:\Program Files\PostgreSQL\16\bin"
  if (-not (Test-Path $pgBin)) {
    $pgRoot = Get-ChildItem "C:\Program Files\PostgreSQL" -Directory -ErrorAction SilentlyContinue |
      Sort-Object Name -Descending | Select-Object -First 1 -ExpandProperty FullName
    if ($pgRoot) { $pgBin = Join-Path $pgRoot "bin" }
  }
  $env:PATH = "$pgBin;$env:PATH"
  $env:PGPASSWORD = "postgres"

  if (-not (Test-Path (Join-Path $pgBin "vector.dll")) -and -not (Get-Command pgvector -ErrorAction SilentlyContinue)) {
    Write-Step "Installing pgvector..."
    $pgvectorUrl = "https://github.com/pgvector/pgvector/releases/download/v0.8.0/pgvector-v0.8.0-pg16-windows-x86_64.zip"
    $tmpZip = Join-Path $env:TEMP "pgvector.zip"
    Invoke-WebRequest $pgvectorUrl -OutFile $tmpZip
    $pgShare = Split-Path $pgBin -Parent
    Expand-Archive $tmpZip -DestinationPath $env:TEMP -Force
    Copy-Item "$env:TEMP\pgvector\lib\*"   "$pgShare\lib\"   -Force -ErrorAction SilentlyContinue
    Copy-Item "$env:TEMP\pgvector\share\*" "$pgShare\share\" -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item $tmpZip -Force
    Write-Ok "pgvector installed"
  }

  Write-Step "Checking that the PostgreSQL server offers pgvector..."
  if ((Invoke-Psql $pgBin "postgres" "SELECT 1 FROM pg_available_extensions WHERE name = 'vector'") -ne "1") {
    $pgVersion = Invoke-Psql $pgBin "postgres" "SHOW server_version"
    $pgShareDir = Invoke-Psql $pgBin "postgres" "SELECT setting FROM pg_config WHERE name = 'SHAREDIR'"
    Write-Fatal ("pgvector (extension 'vector') is not available to the PostgreSQL server.`n  server version : $pgVersion`n  extension dir  : $pgShareDir/extension`n  fix            : install the pgvector build for this server's major version, then re-run.`n  nothing was created: no role, no database.")
  }

  Write-Step "Creating UKAR database role and database..."
  if ((Invoke-Psql $pgBin "postgres" ("SELECT 1 FROM pg_roles WHERE rolname = '{0}'" -f $script:PgRole)) -eq "1") {
    Invoke-Psql $pgBin "postgres" ("ALTER ROLE {0} WITH PASSWORD '{1}'" -f $script:PgRole, $script:PgPassword) | Out-Null
  } else {
    Invoke-Psql $pgBin "postgres" ("CREATE ROLE {0} WITH SUPERUSER LOGIN PASSWORD '{1}'" -f $script:PgRole, $script:PgPassword) | Out-Null
  }
  if ((Invoke-Psql $pgBin "postgres" ("SELECT 1 FROM pg_database WHERE datname = '{0}'" -f $script:PgDb)) -ne "1") {
    Invoke-Psql $pgBin "postgres" ("CREATE DATABASE {0} OWNER {1}" -f $script:PgDb, $script:PgRole) | Out-Null
  }
  Invoke-Psql $pgBin $script:PgDb "CREATE EXTENSION IF NOT EXISTS vector" | Out-Null

  $migrateBin = Join-Path $UkarDir "bin\ukar-migrate.exe"
  if (Test-Path $migrateBin) {
    Write-Step "Running database migrations..."
    $env:UKAR_PG_DSN = $script:PgDsn
    & $migrateBin up
    if ($LASTEXITCODE -ne 0) { Write-Fatal "ukar-migrate up failed (see its error above)" }
    $status = (& $migrateBin status | Out-String).Trim()
    if ($LASTEXITCODE -ne 0) { Write-Fatal "ukar-migrate status failed (see its error above)" }
    if (-not ($status -match '^version=(\d+|none)\s+dirty=(true|false)\s+latest=(\d+)\s+known=(true|false)$')) {
      Write-Fatal "ukar-migrate status output is unreadable: '$status'"
    }
    if ($Matches[2] -ne "false") { Write-Fatal "the database is dirty (a migration failed midway): $status" }
    if ($Matches[4] -ne "true") { Write-Fatal "the applied version is unknown to this ukar-migrate: $status" }
    if ($Matches[1] -eq "none" -or [int64]$Matches[1] -ne [int64]$Matches[3]) {
      Write-Fatal "the database is not at the latest migration: $status"
    }
    Write-Ok "Migrations verified ($status)"
  } else {
    Write-Warn "bin\ukar-migrate.exe not found - migrations were NOT applied. Run ukar-migrate up with UKAR_PG_DSN='$($script:PgDsn -replace '(://[^:]+:)[^@]*@', '$1[MASKED]@')' (the default password)"
  }
}

function Install-Ollama {
  param([string]$PkgMgr)
  if (Get-Command ollama -ErrorAction SilentlyContinue) {
    Write-Ok "Ollama already installed"
  } else {
    Write-Warn "Ollama is required for AI inference (RAG, reasoning, intent) ~500 MB."
    if (-not (Confirm-Step "Install Ollama now?")) {
      Write-Warn "Skipping Ollama — UKAR AI features will be unavailable."
      return
    }
    Write-Step "Installing Ollama..."
    Install-Package "Ollama.Ollama" "ollama" $PkgMgr
    Sync-Path
  }

  Write-Warn "Canonical models: embeddinggemma (~500 MB), gpt-oss:20b (~12 GB), llama3.2 (~2 GB)."
  if (-not (Confirm-Step "Pull canonical models now?")) {
    Write-Warn "Skipping model pull — run: ollama pull embeddinggemma; ollama pull gpt-oss:20b; ollama pull llama3.2"
    return
  }
  Write-Step "Pulling canonical models (this may take several minutes)..."
  foreach ($model in @("embeddinggemma", "gpt-oss:20b", "llama3.2")) {
    try   { ollama pull $model }
    catch { Write-Warn "Failed to pull ${model}: $($_.Exception.Message)" }
  }
  Write-Ok "Ollama models ready"
}

function Install-NodeJs {
  param([string]$PkgMgr)
  if (Get-Command node -ErrorAction SilentlyContinue) {
    Write-Ok "Node.js $(node --version) already installed"
    return
  }
  Write-Step "Installing Node.js LTS..."
  Install-Package "OpenJS.NodeJS.LTS" "nodejs-lts" $PkgMgr
  Sync-Path
  Write-Ok "Node.js installed"
}

# Ensure-Tla: the TLA+ model checker is tlc-rs 0.3.0 or later (no JVM). Its Homebrew tap has
# no Windows build, so this only reports the state. Set UKAR_TLC_RS_BIN to a tlc-rs.exe to use one.
function Ensure-Tla {
  $bin = if ($env:UKAR_TLC_RS_BIN) { $env:UKAR_TLC_RS_BIN } else { (Get-Command tlc-rs -ErrorAction SilentlyContinue).Source }
  if ($bin -and (Test-Path $bin)) {
    Write-Ok "tlc-rs found at $bin (ukar-core needs 0.3.0 or later)"
  } else {
    Write-Warn "tlc-rs not found: formal-spec model checking is off. There is no Windows build; set UKAR_TLC_RS_BIN to a tlc-rs.exe"
  }
}

# Render the Claude-format mcpServers JSON (template with substitutions) to a temp file.
function Get-McpBlockFile {
  $template = Join-Path $UkarDir "config\mcp.json.template"
  if (-not (Test-Path $template)) { Write-Warn "MCP template not found — skipping registration"; return $null }
  if (-not (Get-Command node -ErrorAction SilentlyContinue)) { Write-Warn "node not in PATH — skipping registration"; return $null }
  $renderJs = @"
const fs = require('fs');
const ukarDir = process.argv[2].replace(/\\/g, '/');
const wsId = process.argv[3], tpl = process.argv[4], out = process.argv[5];
const raw = fs.readFileSync(tpl, 'utf8')
  .replace(/\{\{UKAR_DIR\}\}/g, ukarDir.replace(/\//g, '\\\\'))
  .replace(/\{\{WORKSPACE_ID\}\}/g, wsId);
fs.writeFileSync(out, raw);
"@
  $tmpJs    = Join-Path $env:TEMP "ukar-mcp-render.js"
  $blockOut = Join-Path $env:TEMP "ukar-mcp-block.json"
  $renderJs | Out-File -FilePath $tmpJs -Encoding utf8
  node $tmpJs $UkarDir $WorkspaceId $template $blockOut
  Remove-Item $tmpJs -Force
  return $blockOut
}

function Register-Claude {
  param([string]$BlockFile)
  $js = @"
const fs = require('fs');
const parsed = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const dest = process.argv[3];
let existing = {};
if (fs.existsSync(dest)) { try { existing = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
existing.mcpServers = { ...(existing.mcpServers || {}), ...parsed.mcpServers };
fs.writeFileSync(dest, JSON.stringify(existing, null, 2));
"@
  $tmpJs = Join-Path $env:TEMP "ukar-reg-claude.js"
  $js | Out-File -FilePath $tmpJs -Encoding utf8
  node $tmpJs $BlockFile $ClaudeGlobal
  Remove-Item $tmpJs -Force
  Write-Ok "Claude Code config updated ($ClaudeGlobal)"
}

# Register-Cursor merges the rendered mcpServers block into Cursor's GLOBAL
# ~/.cursor/mcp.json — same {command,args,env} stdio shape as Register-Claude,
# no translation needed (unlike Register-Opencode below).
#
# Known gaps, deliberately NOT addressed here (CD-INSTALLER-CURSOR-GOVERNANCE-
# PARITY): no governance hook adapter ships for Cursor yet — Cursor's own
# hooks mechanism has community-reported fail-open bugs (malformed-JSON
# response silently allows instead of blocking; only the first hook in a
# trigger array runs). UKAR's workspace resolution is also cwd-at-spawn,
# cached for the MCP server process's lifetime — correct for Claude Code/
# opencode (one process per terminal session); whether Cursor spawns one
# process per open window/folder for a GLOBAL mcp.json entry, or reuses a
# single process across every window, is unconfirmed.
function Register-Cursor {
  param([string]$BlockFile)
  $dir = Split-Path $CursorConfig -Parent
  if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  $js = @"
const fs = require('fs');
const parsed = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const dest = process.argv[3];
let existing = {};
if (fs.existsSync(dest)) { try { existing = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
existing.mcpServers = { ...(existing.mcpServers || {}), ...parsed.mcpServers };
fs.writeFileSync(dest, JSON.stringify(existing, null, 2));
"@
  $tmpJs = Join-Path $env:TEMP "ukar-reg-cursor.js"
  $js | Out-File -FilePath $tmpJs -Encoding utf8
  node $tmpJs $BlockFile $CursorConfig
  Remove-Item $tmpJs -Force
  Write-Ok "Cursor config updated ($CursorConfig)"
}

function Register-Opencode {
  param([string]$BlockFile)
  $dir = Split-Path $OpencodeConfig -Parent
  if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  $js = @"
const fs = require('fs');
const parsed = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const dest = process.argv[3];
let cfg = {};
if (fs.existsSync(dest)) { try { cfg = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
cfg['`$schema'] = cfg['`$schema'] || 'https://opencode.ai/config.json';
cfg.mcp = cfg.mcp || {};
for (const [name, s] of Object.entries(parsed.mcpServers || {})) {
  const command = [s.command, ...((s.args) || [])];
  const entry = { type: 'local', command, enabled: true };
  if (s.env && Object.keys(s.env).length) entry.environment = s.env;
  cfg.mcp[name] = entry;
}
fs.writeFileSync(dest, JSON.stringify(cfg, null, 2));
"@
  $tmpJs = Join-Path $env:TEMP "ukar-reg-opencode.js"
  $js | Out-File -FilePath $tmpJs -Encoding utf8
  node $tmpJs $BlockFile $OpencodeConfig
  Remove-Item $tmpJs -Force
  Write-Ok "opencode config updated ($OpencodeConfig)"
}

# Register-OpencodePlugin copies the UKAR governance plugin into OpenCode's
# global plugin dir and persists UKAR_CORE_REPO as a User-scope environment
# variable (registry-backed, survives reboots — unlike $env: for the current
# process only), so .opencode\plugins\ukar.ts can resolve scripts\lib\* from
# ANY project directory, not just this checkout (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY).
# Copy, not a symlink (CD-OPENCODE-PLUGIN-INSTALL-DOCS-SYMLINK): creating a
# symlink on Windows requires admin rights or Developer Mode enabled —
# forcing either on every install is worse UX than a plain copy. Trade-off:
# unlike macOS/Linux (symlinked), a future `git pull` in this checkout that
# fixes something in the governance plugin does NOT reach this machine until
# this installer (or at least this function) is run again.
function Register-OpencodePlugin {
  $pluginSrc = Join-Path $UkarDir ".opencode\plugins\ukar.ts"
  if (-not (Test-Path $pluginSrc)) { Write-Warn "opencode plugin not in package — skipping governance plugin registration"; return }
  $pluginDir = Join-Path $env:USERPROFILE ".config\opencode\plugins"
  if (-not (Test-Path $pluginDir)) { New-Item -ItemType Directory -Path $pluginDir -Force | Out-Null }
  Copy-Item $pluginSrc (Join-Path $pluginDir "ukar.ts") -Force
  Write-Ok "OpenCode governance plugin registered ($pluginDir\ukar.ts) — re-run this installer after updating UKAR to pick up plugin fixes"

  [System.Environment]::SetEnvironmentVariable("UKAR_CORE_REPO", $UkarDir, "User")
  $env:UKAR_CORE_REPO = $UkarDir
  Write-Ok "UKAR_CORE_REPO persisted as a user environment variable (open a new shell to pick it up)"
}

function Register-ClaudeHooks {
  if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
    Write-Warn "node not found — skipping Claude hooks registration"
    return
  }
  $dir = Split-Path $ClaudeSettings -Parent
  if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  $ukarDirJs = $UkarDir.Replace('\', '\\')
  $js = @"
const fs = require('fs');
const [,, ukarDir, dest] = process.argv;
let cfg = {};
if (fs.existsSync(dest)) { try { cfg = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {} }
cfg.hooks = cfg.hooks || {};

// Remove stale UKAR-managed entries before re-adding (_ukar marker).
for (const ev of ['PreToolUse', 'PostToolUse', 'SessionStart', 'SessionEnd']) {
  cfg.hooks[ev] = (cfg.hooks[ev] || []).filter(h => !h._ukar);
}

// Register only hooks whose script actually exists — never leave a dangling
// reference in settings.json (v0.4.0 packages shipped without these files).
var H = ukarDir + '/scripts/hooks';
var reg = function (event, matcher, script, async) {
  if (!fs.existsSync(script)) { console.error('[warn] hook ausente no pacote, pulado: ' + script); return; }
  // Quoted, forward slashes: a profile path with a space split the command (CD-A2A-WINDOWS-TRANSPORT).
  var inner = { type: 'command', command: 'node "' + script.replace(/\\/g, '/') + '"' };
  if (async) inner.async = true;
  (cfg.hooks[event] = cfg.hooks[event] || []).push({ _ukar: true, matcher: matcher, hooks: [inner] });
};
reg('PreToolUse',  'mcp__ukar-code__file_read', H + '/pretooluse-file-read-rag-hint.js', false);
reg('PostToolUse', 'Bash',                     H + '/rag-sync.js', true);
// A2A (EP-123): a2a-stop on SessionEnd, NEVER Stop (CD-A2A-STOP-SESSIONEND).
reg('SessionStart', '',  H + '/a2a-session.js', true);
reg('PreToolUse',   '*', H + '/a2a-receive.js', false);
reg('SessionEnd',   '',  H + '/a2a-stop.js', false);
// Governance guardrails (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY) — blanket
// matcher, same as a2a-receive.js above: each internal policy in
// scripts/lib/ukar-policy.js filters by toolName itself.
reg('PreToolUse',   '*', H + '/guardrails.js', false);

fs.writeFileSync(dest, JSON.stringify(cfg, null, 2));
"@
  $tmpJs = Join-Path $env:TEMP "ukar-reg-hooks.js"
  $js | Out-File -FilePath $tmpJs -Encoding utf8
  node $tmpJs $UkarDir $ClaudeSettings
  Remove-Item $tmpJs -Force
  Write-Ok "Claude Code hooks registered ($ClaudeSettings)"
}

# The statusline is a bash+jq script — there is no supported way to run it on
# Windows, so it is never registered here (registering 'bash <path>' broke
# Claude Code statuslines on v0.4.0 installs).
function Register-Clis {
  $blockFile = Get-McpBlockFile
  if (-not $blockFile) { return }
  switch ($Cli) {
    "claude"   { Register-Claude $blockFile; Register-ClaudeHooks }
    "opencode" { Register-Opencode $blockFile; Register-OpencodePlugin }
    "cursor"   { Register-Cursor $blockFile }
    "all"      { Register-Claude $blockFile; Register-ClaudeHooks; Register-Opencode $blockFile; Register-OpencodePlugin; Register-Cursor $blockFile }
    default    { Register-Claude $blockFile; Register-ClaudeHooks; Register-Opencode $blockFile; Register-OpencodePlugin }
  }
  Remove-Item $blockFile -Force -ErrorAction SilentlyContinue
}

function Install-GitHooks {
  if (Test-Path (Join-Path $UkarDir ".git")) {
    Push-Location $UkarDir
    git config core.hooksPath scripts/hooks
    Pop-Location
    Write-Ok "Git hooks configured"
  }
}

function Install-LspServers {
  param([string]$PkgMgr)
  if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
    Write-Warn "Node.js not found — skipping npm-based LSP servers"
    return
  }

  # bash/shell → bash-language-server@5.1.2
  if (-not (Get-Command bash-language-server -ErrorAction SilentlyContinue)) {
    Write-Step "Installing bash-language-server..."
    npm install -g "@bash-lsp/bash-language-server@5.1.2"
    Write-Ok "bash-language-server installed"
  } else { Write-Ok "bash-language-server already installed" }

  # Terraform/HCL → terraform-ls via winget
  if (-not (Get-Command terraform-ls -ErrorAction SilentlyContinue)) {
    Write-Step "Installing terraform-ls..."
    try {
      winget install --id Hashicorp.Terraform-ls --accept-package-agreements --accept-source-agreements -e
      Write-Ok "terraform-ls installed"
    } catch { Write-Warn "terraform-ls: install failed — install manually from https://github.com/hashicorp/terraform-ls/releases/tag/v0.35.0" }
  } else { Write-Ok "terraform-ls already installed" }

  # YAML → yaml-language-server@1.15.0
  if (-not (Get-Command yaml-language-server -ErrorAction SilentlyContinue)) {
    Write-Step "Installing yaml-language-server..."
    npm install -g "yaml-language-server@1.15.0"
    Write-Ok "yaml-language-server installed"
  } else { Write-Ok "yaml-language-server already installed" }

  # JSON → vscode-json-languageserver via vscode-langservers-extracted@4.10.0
  if (-not (Get-Command vscode-json-languageserver -ErrorAction SilentlyContinue)) {
    Write-Step "Installing vscode-json-languageserver..."
    npm install -g "vscode-langservers-extracted@4.10.0"
    Write-Ok "vscode-json-languageserver installed"
  } else { Write-Ok "vscode-json-languageserver already installed" }

  # TOML → taplo via cargo or winget
  if (-not (Get-Command taplo -ErrorAction SilentlyContinue)) {
    Write-Step "Installing taplo..."
    if (Get-Command cargo -ErrorAction SilentlyContinue) {
      cargo install taplo-cli
      Write-Ok "taplo installed via cargo"
    } else {
      try {
        winget install --id tamasfe.taplo --accept-package-agreements --accept-source-agreements -e
        Write-Ok "taplo installed via winget"
      } catch { Write-Warn "taplo: install cargo (rustup.rs) then run: cargo install taplo-cli" }
    }
  } else { Write-Ok "taplo already installed" }

  # Dockerfile → dockerfile-language-server-nodejs@0.13.0
  if (-not (Get-Command docker-langserver -ErrorAction SilentlyContinue)) {
    Write-Step "Installing dockerfile-language-server..."
    npm install -g "dockerfile-language-server-nodejs@0.13.0"
    Write-Ok "docker-langserver installed"
  } else { Write-Ok "docker-langserver already installed" }
}

function Main {
  if (-not (Test-Admin)) { Write-Warn "Not running as Administrator — some steps may require elevation" }

  Write-Step "UKAR installer — Windows"
  Write-Step "UkarDir: $UkarDir"
  Write-Step "WorkspaceId: $WorkspaceId"
  if ($script:AssumeYes) { Write-Step "Unattended mode (zero-touch)" }
  Write-Step "CLI config target: $Cli"

  $pm = Get-PackageManager
  Write-Step "Using package manager: $pm"

  Install-Postgres  $pm
  Install-Ollama    $pm
  Install-NodeJs    $pm
  Install-LspServers $pm
  Ensure-Tla
  Register-Clis
  Install-GitHooks

  Write-Ok "UKAR install complete"
  Write-Step "Start UKAR: $UkarDir\scripts\start-ukar.bat"
}

Main
