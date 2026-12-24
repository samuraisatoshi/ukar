@echo off
rem ukar-bootstrap-wait.bat PORT — polls /health, then POSTs /tools/bootstrap once
rem the server answers (up to ~20s). Best-effort, silent, meant to be launched
rem detached (start /b) from start-ukar.bat / dev launchers — never blocks or
rem fails the caller. Syncs .ukar/commands/global/*.md into
rem %USERPROFILE%\.claude\commands and %APPDATA%\opencode\commands, among other
rem one-time setup steps, since POST /tools/bootstrap never runs automatically
rem at process start.
setlocal EnableDelayedExpansion
set "PORT=%~1"
if not defined PORT set "PORT=6583"
set "LOG=%TEMP%\ukar-bootstrap.log"

for /l %%i in (1,1,40) do (
  curl -s -o nul -w "%%{http_code}" "http://127.0.0.1:%PORT%/health" 2>nul | findstr /c:"200" >nul
  if not errorlevel 1 (
    curl -s -X POST "http://127.0.0.1:%PORT%/tools/bootstrap" -H "Content-Type: application/json" -d "{}" > "%LOG%" 2>&1
    goto :done
  )
  timeout /t 1 /nobreak >nul
)
:done
endlocal
