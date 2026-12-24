# Ukar Install — Claude Code Execution Guide

Claude Code reads and runs this file.
Follow every step in order. Do not skip steps.
Do not ask the user for confirmation unless a step tells you to.

---

## Step 0 — Detect environment

Run these commands to detect the OS and verify the package files:

```bash
uname -s   # Darwin = macOS, Linux = Linux
# Windows: $env:OS = "Windows_NT" in PowerShell
pwd        # confirm you are in the Ukar distribution directory
ls bin/    # verify ukar-core (or ukar-core.exe) and ukar-migrate are present
```

Set `UKAR_DIR` to the current working directory (the Ukar distribution root).

If `bin/ukar-core` (or `bin/ukar-core.exe`) does not exist, stop. Tell the user the distribution package is incomplete.

---

## Step 1 — Run the installer (canonical wizard binary)

The package includes a cross-platform installer binary.
Use unattended mode when Claude Code runs the install:

```bash
# macOS / Linux
./bin/ukar-install --yes --ukar-dir "$PWD" --cli claude

# Windows (PowerShell)
.\bin\ukar-install.exe --yes --ukar-dir (Get-Location).Path --cli claude
```

`--cli` selects the CLI tools that receive MCP server and governance hook registration.
Valid values are `claude` (default), `opencode`, `cursor`, `both` (claude and opencode), and `all` (claude, opencode, and cursor).
Use `claude` when you run as Claude Code.
Pass `opencode`, `both`, or `all` only if the user also uses OpenCode or Cursor.

Expected result: the installer exits with code 0 and prints the installation complete message.
The installer installs missing dependencies (PostgreSQL 16 + pgvector, Ollama + models, Node.js).
It also runs migrations, registers MCP servers and hooks, and runs a final check.

Fallback (legacy platform scripts with the same result):

```bash
# macOS
bash scripts/install-macos.sh --yes --ukar-dir "$PWD"

# Linux
bash scripts/install-linux.sh --yes --ukar-dir "$PWD"
```

```powershell
# Windows
Set-ExecutionPolicy RemoteSigned -Scope CurrentUser -Force
.\scripts\install.ps1 -Yes -UkarDir (Get-Location).Path
```

If a `sudo` prompt appears on Linux, inform the user and wait.
Do not try to supply the password.

---

## Step 2 — Verify PostgreSQL

```bash
# macOS / Linux
psql postgres://ukar@localhost/ukar -c "SELECT version();"

# Windows (PowerShell)
$env:PGPASSWORD = "ukar"
psql -U ukar -d ukar -c "SELECT version();"
```

Expected result: the command returns a PostgreSQL 16.x version string.
If the connection fails, check that the `postgresql@16` service runs:

```bash
# macOS
brew services list | grep postgresql

# Linux
systemctl status postgresql

# Windows
Get-Service -Name postgresql*
```

---

## Step 3 — Verify pgvector extension

```bash
psql postgres://ukar@localhost/ukar -c "CREATE EXTENSION IF NOT EXISTS vector; SELECT extversion FROM pg_extension WHERE extname='vector';"
```

Expected result: the command returns the `vector` extension version string (for example, `0.8.0`).

---

## Step 4 — Run database migrations

```bash
# macOS / Linux
UKAR_DB_URL="postgres://ukar@localhost/ukar" bin/ukar-migrate up

# Windows (PowerShell)
$env:UKAR_DB_URL = "postgres://ukar:ukar@localhost/ukar"
.\bin\ukar-migrate.exe up
```

Expected result: the command applies migrations without errors.
`No migrations to apply` also means the database is up to date.

---

## Step 5 — Verify Ollama and canonical models

On a low-resource host (Windows, 16GB RAM or less, no dedicated GPU), `ukar-install` can skip local Ollama (`CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY`).
Check `~/.ukar/env` for `OLLAMA_URL` first.
If `OLLAMA_URL` is absent, skip this step.
Features that need local inference automatically fall back to the `claude` CLI headless backend.
Do not treat a missing Ollama install as an error on this host type.
If `OLLAMA_URL` is present with `OLLAMA_REASONING_MODEL=gpt-oss:20b-cloud`, `ollama list` does not include `gpt-oss:20b` by design.
In that case, only `embeddinggemma` and `llama3.2` must exist locally.

```bash
ollama list
```

Expected output includes all three models:
- `embeddinggemma`
- `gpt-oss:20b`
- `llama3.2`

If any model does not appear in the output, pull it:

```bash
ollama pull <missing-model-name>
```

---

## Step 6 — Verify TLA+ tooling (OPTIONAL — do not fail the install)

TLA+ model checking uses the `tlc-rs` binary and needs no Java.
Install it with `brew install samuraisatoshi/tap/tlc-rs`, or set `UKAR_TLC_RS_BIN` to the binary path.
If `tlc-rs --version` fails, report a warning and continue.
This step never blocks the install.

---

## Step 7 — Verify MCP server registration

The installer registers MCP servers in the Claude Code global config `~/.claude.json`.
On Windows, this path is `%USERPROFILE%\.claude.json`.
Hooks and the status line live in `~/.claude/settings.json`.

```bash
# macOS / Linux
grep -c "ukar-kanban" ~/.claude.json

# Windows (PowerShell)
Select-String -Path "$env:USERPROFILE\.claude.json" -Pattern "ukar-kanban" -Quiet
```

Expected result: at least one match for `ukar-kanban`.
If `--cli` includes `opencode` or `all`, check the OpenCode registration too.
The OpenCode config lives at `~/.config/opencode/` on macOS and Linux, and `%APPDATA%\opencode\` on Windows.
Verify that `.opencode/plugins/ukar.ts` exists as a symlink on macOS and Linux.
On Windows, verify that it exists as a copy. See the OpenCode section in `docs/Install.md` for details.
If the file or entry does not exist, run `bin/ukar-install` again, or generate it manually:

```bash
# macOS / Linux — substitute actual path
node -e "
const fs = require('fs');
const tpl = fs.readFileSync('config/mcp.json.template', 'utf8')
  .replace(/\{\{UKAR_DIR\}\}/g, process.env.PWD)
  .replace(/\{\{WORKSPACE_ID\}\}/g, 'default');
const dest = require('os').homedir() + '/.claude.json';
let cfg = {};
try { cfg = JSON.parse(fs.readFileSync(dest, 'utf8')); } catch {}
cfg.mcpServers = { ...(cfg.mcpServers||{}), ...JSON.parse(tpl).mcpServers };
fs.writeFileSync(dest, JSON.stringify(cfg, null, 2));
console.log('written', dest);
"
```

Verify that no registered hook points to a missing file (missing hook paths broke v0.4.0 installs):

```bash
# macOS / Linux — every 'node <path>' hook command in settings.json must exist
node -e "
const fs=require('fs'),os=require('os');
let cfg={}; try{cfg=JSON.parse(fs.readFileSync(os.homedir()+'/.claude/settings.json','utf8'))}catch{}
for (const evt of Object.values(cfg.hooks||{}))
  for (const e of evt) for (const h of (e.hooks||[])) {
    const m = /^(?:node|bash) (.+)$/.exec(h.command||'');
    if (m && !fs.existsSync(m[1])) console.log('DANGLING:', m[1]);
  }
"
```

Expected result: no `DANGLING:` output.
If any `DANGLING:` line appears, run `bin/ukar-install` again.
The installer removes stale Ukar entries and registers only existing files.

---

## Step 8 — Start Ukar Core

```bash
# macOS / Linux
bash scripts/start-ukar.sh

# Windows
.\scripts\start-ukar.bat
```

Wait 3 seconds. Then verify that `ukar-core` listens on port 6583:

```bash
# macOS / Linux
curl -s http://127.0.0.1:6583/health

# Windows (PowerShell)
Invoke-RestMethod http://127.0.0.1:6583/health
```

Expected result: a JSON response with `{"status":"ok"}` or similar.
If the port does not listen after 10 seconds, check the log output from `start-ukar.sh`.

---

## Step 9 — Report install result to user

After all steps pass, send this report:

```text
Ukar is installed and running.

  Core:    http://127.0.0.1:6583
  MCP:     registered in Claude Code settings
  Models:  embeddinggemma, gpt-oss:20b, llama3.2

Restart Claude Code to load the new MCP servers.
```

If any step fails, report the exact failed step and error message.
Do not continue past a failed step.

---

## Error handling rules for Claude Code

- A non-zero exit code from any shell command means a failure. Stop and report it.
- A missing binary (`command not found`, `No such file`) means a dependency is not present.
- Identify the missing dependency and show the manual install command from `INSTALL.md`.
- Do not suppress errors. Do not retry silently.
- Report every failure to the user with the exact error output.
- If a `sudo` step returns permission denied, ask the user to run it manually in a terminal. Then continue from the next step.
