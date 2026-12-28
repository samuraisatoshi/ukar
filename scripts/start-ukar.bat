@echo off
rem start-ukar.bat — starts ukar-core on Windows with required environment variables.
rem Usage: scripts\start-ukar.bat [--daemon]
setlocal EnableDelayedExpansion

rem ── Project root = parent of this script's directory ─────────────────────────
set "SCRIPT_DIR=%~dp0"
for %%I in ("%SCRIPT_DIR%..") do set "PROJECT_ROOT=%%~fI"

rem ── Load ~/.ukar/env (KEY=VALUE lines, written by ukar-install) ────────────────
if exist "%USERPROFILE%\.ukar\env" (
  for /f "usebackq eol=# tokens=1,* delims==" %%A in ("%USERPROFILE%\.ukar\env") do (
    if not defined %%A set "%%A=%%B"
  )
)

rem ── Defaults (only when not already set) ─────────────────────────────────────
if not defined UKAR_PG_DSN set "UKAR_PG_DSN=postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
if not defined UKAR_WORKSPACE_ID set "UKAR_WORKSPACE_ID=default"
if not defined VAULT_BASE_PATH set "VAULT_BASE_PATH=%PROJECT_ROOT%\obsidian-vault"
if not defined HANDOFF_BASE_PATH set "HANDOFF_BASE_PATH=%PROJECT_ROOT%\.ukar\handoffs"
if not defined GRADLE_BASE_PATH set "GRADLE_BASE_PATH=%PROJECT_ROOT%\.ukar\gradle"
if not defined FILE_BASE_PATH set "FILE_BASE_PATH=%PROJECT_ROOT%"
if not defined UKAR_ANALYZE_BASE set "UKAR_ANALYZE_BASE=%FILE_BASE_PATH%"
if not defined UKAR_AI_PROVIDERS_PATH if exist "%USERPROFILE%\.ukar\ai-providers.yaml" set "UKAR_AI_PROVIDERS_PATH=%USERPROFILE%\.ukar\ai-providers.yaml"
if not defined OLLAMA_URL (
  if not defined UKAR_AI_PROVIDERS_PATH (
    if not defined UKAR_AI_PROVIDER set "OLLAMA_URL=http://localhost:11434"
    if /i "%UKAR_AI_PROVIDER%"=="ollama" set "OLLAMA_URL=http://localhost:11434"
  )
)
if not defined UKAR_AGENTS_PATH set "UKAR_AGENTS_PATH=%PROJECT_ROOT%\ukar-agents.yaml"
if not defined WORKTREE_BASE_PATH set "WORKTREE_BASE_PATH=%PROJECT_ROOT%\.claude\worktrees"
if not defined REPO_ROOT set "REPO_ROOT=%PROJECT_ROOT%"
if not defined UKAR_ORACLE_GUIDES_PATH set "UKAR_ORACLE_GUIDES_PATH=%PROJECT_ROOT%\docs\oracle-guides"
if not defined UKAR_ADDR set "UKAR_ADDR=127.0.0.1:6583"

rem Extract port from UKAR_ADDR (text after the last ':')
for %%P in ("%UKAR_ADDR::=" "%") do set "UKAR_PORT=%%~P"

rem ── Resolve binary: package layout (bin\) → dev build (dist\) → PATH ─────────
set "BINARY="
if exist "%PROJECT_ROOT%\bin\ukar-core.exe" set "BINARY=%PROJECT_ROOT%\bin\ukar-core.exe"
if not defined BINARY if exist "%PROJECT_ROOT%\dist\ukar-core.exe" set "BINARY=%PROJECT_ROOT%\dist\ukar-core.exe"
if not defined BINARY (
  where ukar-core.exe >nul 2>&1 && set "BINARY=ukar-core.exe"
)
if not defined BINARY (
  echo FATAL: ukar-core.exe not found. Run bin\ukar-install.exe first, or check the package contents.
  exit /b 1
)

echo Starting ukar-core...
echo   binary    : %BINARY%
echo   workspace : %UKAR_WORKSPACE_ID%
echo   addr      : %UKAR_ADDR%

rem ── Single-instance: stop any process already listening on the port ──────────
for /f "tokens=5" %%K in ('netstat -ano ^| findstr /r ":%UKAR_PORT% .*LISTENING"') do (
  echo   Stopping existing ukar-core on :%UKAR_PORT% ^(PID %%K^)...
  taskkill /PID %%K /F >nul 2>&1
)

rem ── Auto-bootstrap (best-effort, non-blocking) ────────────────────────────────
rem Global commands (.ukar/commands/global/*.md -> %USERPROFILE%\.claude\commands +
rem %USERPROFILE%\.config\opencode\commands) only sync when POST /tools/bootstrap
rem is called explicitly — never automatically at process start. Launch the
rem detached helper so every machine picks up global-command updates on every
rem start without a manual MCP call; it never blocks or fails this script.
start "ukar-bootstrap" /b cmd /c "%SCRIPT_DIR%ukar-bootstrap-wait.bat" "%UKAR_PORT%"

if /i "%~1"=="--daemon" (
  start "ukar-core" /b "%BINARY%" > "%TEMP%\ukar-core.log" 2>&1
  echo ukar-core started in background ^(logs: %TEMP%\ukar-core.log^)

) else (
  "%BINARY%"
)

endlocal
