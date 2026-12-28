# Ukar Install — Autonomous LLM-Agent Execution Guide

Any LLM coding agent (Grok Build / Grok Bots, Claude Code, OpenCode, Codex, Antigravity, or Cursor) reads and runs this file.
Follow every step in order. Do not skip steps.
Do not ask the user for confirmation unless a step explicitly requires human input (such as a `sudo` password).

---

## Step 0 — Detect OS and verify package contents

Run these commands from the extracted Ukar distribution root:

```bash
uname -s   # Darwin = macOS, Linux = Linux
# Windows: $env:OS = "Windows_NT" in PowerShell
pwd
ls bin/    # expect: ukar-core, ukar-migrate, ukar-install, ukar-cli (or .exe on Windows)
ls config/ # expect: ukar.yaml, ai-providers.yaml, mcp.json.template
ls docs/   # expect: oracle-guides/ and Workspace-Portability.md
```

Set `UKAR_DIR` to the current working directory.
If any required binary in `bin/` or `docs/oracle-guides/` is missing, stop and report an incomplete distribution package.

---

## Step 1 — Run unattended install and register harnesses

Run the bundled cross-platform installer in unattended mode:

```bash
# macOS / Linux
./bin/ukar-install --yes --ukar-dir "$PWD" --cli claude --ai-provider auto

# Windows (PowerShell)
.\bin\ukar-install.exe --yes --ukar-dir (Get-Location).Path --cli claude
```

`--cli` accepts `claude`, `opencode`, `cursor`, `both` (claude + opencode), or `all` (claude + opencode + cursor).

For multi-harness registration (including **Grok Build / Grok Bots**, Codex, Antigravity, Claude Code, OpenCode, and Cursor) over Streamable HTTP with zero global `UKAR_WORKSPACE_ID` pin, run:

```bash
# Replace <harness> with: grok | claude | opencode | codex | antigravity | cursor | all
node scripts/register-all.js --dry-run --harness <harness> --transport http
node scripts/register-all.js --harness <harness> --transport http
```

Fallback (legacy platform scripts if `ukar-install` is not used):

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

If a `sudo` prompt appears, stop and ask the user to run that command manually. Do not try to supply a password.

---

## Step 2 — Verify PostgreSQL

```bash
# macOS / Linux
psql postgres://ukar@localhost/ukar -c "SELECT version();"

# Windows (PowerShell)
$env:PGPASSWORD = "ukar"
psql -U ukar -d ukar -c "SELECT version();"
```

Expected result: PostgreSQL 16+ version string.
If connection fails, inspect service state:

```bash
# macOS
brew services list | grep postgresql
# Linux
systemctl status postgresql
# Windows
Get-Service -Name postgresql*
```

---

## Step 3 — Verify `pgvector` extension

```bash
psql postgres://ukar@localhost/ukar -c "CREATE EXTENSION IF NOT EXISTS vector; SELECT extversion FROM pg_extension WHERE extname='vector';"
```

Expected result: a `vector` extension version string (for example, `0.8.0`).

---

## Step 4 — Run database migrations

```bash
# macOS / Linux
UKAR_DB_URL="postgres://ukar@localhost/ukar" ./bin/ukar-migrate up

# Windows (PowerShell)
$env:UKAR_DB_URL = "postgres://ukar:ukar@localhost/ukar"
.\bin\ukar-migrate.exe up
```

Expected result: migrations succeed or print `No migrations to apply`.

---

## Step 5 — Verify AI provider configuration (`config/ai-providers.yaml`) and models

Starting in `v1.19.0` (`EP-AI-CONFIG-01`), Ukar contains zero hardcoded provider or model literals in Go code.
Role models resolve from `config/ai-providers.yaml` (override path with `UKAR_AI_PROVIDERS_PATH`).
A missing role model or undefined provider fails closed with `ErrNotConfigured`.

Check `~/.ukar/env` for `UKAR_AI_PROVIDER`, `UKAR_AI_PROVIDERS_PATH`, and `OLLAMA_URL`:

- Local Ollama and Magnitude are defaults only when already installed on a capable host (GPU or >24 GB RAM).
- On no-GPU or low-resource hosts (up to 24 GB RAM on Linux/Windows/macOS Intel, or up to 16 GB unified RAM on Apple Silicon), pass `--ai-provider` during install (or pick interactively):
  - **Harness CLI (no API key needed):** `antigravity` (`agy`), `grok-build` (`grok`), `opencode-cli` (`opencode`), `claude-cli` (`claude`)
  - **API Key (native protocol, never OpenAI-forced):**
    - `ollama-cloud` (`OLLAMA_API_KEY`, native `/api/chat` + `/api/embed` at `https://ollama.com`)
    - `opencode-api` (`OPENCODE_API_KEY`, native OpenCode Zen multi-protocol router at `https://opencode.ai/zen/v1`)
    - `grok-bot` (`XAI_API_KEY`, native xAI `/v1/responses` at `https://api.x.ai`)
    - `gemini-api` (`GEMINI_API_KEY`, native Gemini `generateContent` + `embedContent`)
- If `UKAR_AI_PROVIDER` is `ollama` (and `OLLAMA_URL` is configured), verify the configured models exist locally:

```bash
ollama list
```

Pull any missing model configured in `config/ai-providers.yaml` or `~/.ukar/ai-providers.yaml`:

```bash
ollama pull <missing-model-name>
```

- Never put literal API keys in YAML — store them in `~/.ukar/env` (mode `0600`) or environment variables referenced via `api_key_env`.

---

## Step 6 — Verify optional tools (`tipiti` and `tlc-rs`)

These checks are non-blocking. Log a warning and continue if either binary is absent.

- **Tipiti (for workspace export and zero-extract NFSv3 import):**
  Lookup order is explicit path, `TIPITI_BIN`, `PATH`, `/opt/homebrew/bin/tipiti`, then `/usr/local/bin/tipiti`.

```bash
tipiti --version
```

- **tlc-rs (for formal TLA+ model checking):**

```bash
tlc-rs --version
```

---

## Step 7 — Verify MCP registration and zero dangling hooks

If using Claude Code (`~/.claude.json` and `~/.claude/settings.json`):

```bash
grep -c "ukar-kanban" ~/.claude.json
```

Check that no registered hook points to a missing file:

```bash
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

Expected result: no `DANGLING:` output. If any appears, rerun `./bin/ukar-install`.

For Streamable HTTP harnesses (including Grok Build, OpenCode, Codex, and Antigravity), confirm the harness config points to `http://127.0.0.1:6583/mcp/<profile>` (or the remote Tailscale URL) without a global `UKAR_WORKSPACE_ID`.

---

## Step 8 — Start `ukar-core` and verify healthcheck

Install and start the background service (preferred):

```bash
node scripts/install-service.js --install
```

Or run directly:

```bash
# macOS / Linux
bash scripts/start-ukar.sh

# Windows
.\scripts\start-ukar.bat
```

Wait 3 seconds, then check `GET /tools/healthcheck`:

```bash
# macOS / Linux
curl -fsS http://127.0.0.1:6583/tools/healthcheck

# Windows (PowerShell)
Invoke-RestMethod http://127.0.0.1:6583/tools/healthcheck
```

Verify:
- `components.daemon.status` is `"ok"` and matches the installed version.
- `components.pg.status` is `"ok"`.
- `components.broker.status` is `"ok"`.
- `components.ai_provider.status` is `"ok"` for your configured provider (local Ollama is skipped cleanly when another provider is active).
- `components.tipiti.status` is `"ok"` if `tipiti` is installed (required for Step 10).

---

## Step 9 — Bootstrap and reindex Oracle (REQUIRED on install AND upgrade)

`ukar-core` skips boot-time Oracle auto-indexing whenever the Oracle RAG namespace already contains chunks.
Therefore, on **every fresh install and every upgrade**, run an explicit reindex to load all guides from `docs/oracle-guides/`.

Set auth header arguments if `UKAR_API_TOKEN` is configured:

```bash
AUTH_ARGS=()
if [ -n "${UKAR_API_TOKEN:-}" ]; then
  AUTH_ARGS=(-H "Authorization: Bearer ${UKAR_API_TOKEN}")
fi

# 1. Start full Oracle reindex (async)
curl -fsS -X POST "${AUTH_ARGS[@]}" http://127.0.0.1:6583/tools/oracle.reindex

# 2. Poll until running == false
for i in $(seq 1 60); do
  RESP=$(curl -fsS "${AUTH_ARGS[@]}" http://127.0.0.1:6583/tools/oracle.reindex-status)
  echo "$RESP"
  echo "$RESP" | grep -q '"running":false' && break
  sleep 2
done

# 3. Verify Oracle answers workspace portability queries
curl -fsS -X POST "${AUTH_ARGS[@]}" \
  -H "Content-Type: application/json" \
  -d '{"intent":"how to export and import a workspace between computers using tipiti and nfsv3"}' \
  http://127.0.0.1:6583/tools/oracle.consult
```

Expected result:
- `oracle.reindex-status` finishes with `"running": false`, no `"last_error"`, and `indexed_files > 0`.
- `oracle.consult` returns `"covered": true` with `workspace-portability` as the recommended tool.

If `oracle.consult` returns `"covered": false` or references the wrong guide, check `UKAR_ORACLE_GUIDES_PATH` points to `<UKAR_DIR>/docs/oracle-guides` and rerun Step 9.

---

## Step 10 — Import a transferred workspace `.tipiti` archive (OPTIONAL)

Use this step only when migrating a workspace from another machine.
`workspace.import` is workspace-free — it works before any workspace is registered locally.
See `docs/Workspace-Portability.md` for full details.

```bash
# CLI (preferred)
./bin/ukar-cli workspace import \
  --archive /absolute/path/to/workspace.tipiti \
  --target-dir /absolute/path/to/target/project

# HTTP equivalent
curl -fsS -X POST "${AUTH_ARGS[@]}" \
  -H "Content-Type: application/json" \
  -d '{"archive_path":"/absolute/path/to/workspace.tipiti","target_dir":"/absolute/path/to/target/project"}' \
  http://127.0.0.1:6583/tools/workspace.import
```

Rules for LLM agents:
- Never extract a `.tipiti` archive manually to disk before import.
- Never run OS `mount_nfs` manually; `ukar-core` runs `tipiti mount --serve-only` and streams over its pure-Go NFSv3 RPC client (`mount_mode: "nfsv3-ro"`, `zero_extract: true`).
- Always pass absolute paths for `--archive` and `--target-dir`.
- For an `orchestrator` workspace with child `component` workspaces, **always import the parent `orchestrator` first**, then each child `component`.

---

## Step 11 — Reconnect MCP sessions and report result

`ukar-core` advertises `tools.listChanged: false`, so any MCP session already open before an upgrade caches the old tool list.
Restart or reconnect every active agent session so it loads the updated tools (including `workspace_export` and `workspace_import`).

After all steps pass, send this summary:

```text
Ukar is installed, bootstrapped, and running.

  Core:      http://127.0.0.1:6583 (version verified via /tools/healthcheck)
  CLI:       ./bin/ukar-cli
  AI config: config/ai-providers.yaml
  Oracle:    reindexed and verified (workspace-portability covered)
  Tipiti:    <ok | not installed>
  Harnesses: <registered harnesses>

Restart or reconnect active agent sessions to load the latest MCP tool list.
```

---

## Error handling rules for LLM agents

- Any non-zero exit code is a failure. Stop and report the exact step and error output.
- Do not suppress errors or retry silently.
- Missing optional binaries (`tipiti`, `tlc-rs`) produce a warning only and do not abort the install.
- If a `sudo` step requires a password, pause and ask the human user to execute it manually, then resume from the next step.
