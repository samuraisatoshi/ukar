# Ukar Install — Autonomous LLM-Agent Execution Guide

Any LLM coding agent (Antigravity, Claude Code, Codex, Cursor, OpenCode, Grok Build, or Grok Bots) executes this file.
Follow every step in order. Do not skip steps.
Do not ask the user for confirmation unless a step requires human input (such as a `sudo` password).

> **CRITICAL RULE:** **NEVER run `git clone` of `samuraisatoshi/ukar` to install Ukar.**
> Install only from **Homebrew** (`samuraisatoshi/tap/ukar`) or **prebuilt GitHub Release archives** with `SHA256SUMS` verification.

---

## Step 0 — Acquire Ukar (Zero `git clone`)

Detect the operating system first:

```bash
uname -s   # Darwin = macOS, Linux = Linux
uname -m   # arm64 | x86_64
# Windows: check $env:OS in PowerShell
```

### Option A — macOS & Linux via Homebrew (Preferred)

Check if `brew` is available (`command -v brew`). If yes:

```bash
brew tap samuraisatoshi/tap
brew trust samuraisatoshi/tap/ukar || true
brew install samuraisatoshi/tap/ukar || brew upgrade samuraisatoshi/tap/ukar
which ukar-install ukar-core ukar-migrate ukar-cli
ukar-core --version
```

The Homebrew formula installs the complete self-contained bundle under `libexec` and links all four binaries into `PATH`.
Proceed directly to **Step 1**.

### Option A2 — Conda / Mamba / Micromamba / Pixi (macOS, Linux, Windows)

If `conda`, `mamba`, `micromamba`, or `pixi` is available:

```bash
conda install -y -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-core --version
```

Proceed directly to **Step 1** (`ukar-install --yes --cli all --ai-provider auto`).

### Option B — Direct GitHub Release Binary (No Homebrew, No `git clone`)

Use this option on Windows, on Linux without Homebrew, or on macOS without Homebrew.

**macOS / Linux:**

```bash
TAG=$(curl -fsSL https://api.github.com/repos/samuraisatoshi/ukar/releases/latest | node -e "const d=JSON.parse(require('fs').readFileSync(0,'utf8')); console.log(d.tag_name)")
OS=$(uname -s); ARCH=$(uname -m)
case "${OS}/${ARCH}" in
  Darwin/arm64)  LABEL="mac-apple-silicon" ;;
  Darwin/x86_64) LABEL="mac-intel" ;;
  Linux/x86_64)  LABEL="linux-x86_64" ;;
  Linux/arm64)   LABEL="linux-arm64" ;;
  *) echo "Unsupported platform: ${OS}/${ARCH}"; exit 1 ;;
esac

TMP=$(mktemp -d)
BASE="https://github.com/samuraisatoshi/ukar/releases/download/${TAG}"
curl -fsSL "${BASE}/ukar-${TAG}-${LABEL}.tar.gz" -o "${TMP}/ukar-${TAG}-${LABEL}.tar.gz"
curl -fsSL "${BASE}/SHA256SUMS" -o "${TMP}/SHA256SUMS"
(cd "${TMP}" && shasum -a 256 -c SHA256SUMS --ignore-missing)
tar -xzf "${TMP}/ukar-${TAG}-${LABEL}.tar.gz" -C "${TMP}"
# macOS Gatekeeper (only if needed on direct archive downloads):
# xattr -dr com.apple.quarantine "${TMP}/ukar-${TAG}-${LABEL}"
export UKAR_SRC="${TMP}/ukar-${TAG}-${LABEL}"
ls "${UKAR_SRC}/bin" "${UKAR_SRC}/config" "${UKAR_SRC}/docs/oracle-guides"
```

**Windows (PowerShell):**

```powershell
$rel = Invoke-RestMethod "https://api.github.com/repos/samuraisatoshi/ukar/releases/latest"
$tag = $rel.tag_name
$tmp = Join-Path $env:TEMP "ukar-dl"
New-Item -ItemType Directory -Force -Path $tmp | Out-Null
$zip = "ukar-$tag-windows.zip"
$base = "https://github.com/samuraisatoshi/ukar/releases/download/$tag"
Invoke-WebRequest "$base/$zip" -OutFile "$tmp\$zip"
Invoke-WebRequest "$base/SHA256SUMS" -OutFile "$tmp\SHA256SUMS"
$expected = (Select-String -Path "$tmp\SHA256SUMS" -Pattern $zip | ForEach-Object { ($_ -split '\s+')[0] }).ToUpper()
$actual = (Get-FileHash "$tmp\$zip" -Algorithm SHA256).Hash.ToUpper()
if ($actual -ne $expected) { throw "SHA256 mismatch for $zip" }
Expand-Archive "$tmp\$zip" -DestinationPath $tmp -Force
$env:UKAR_SRC = "$tmp\ukar-$tag-windows"
```

If any binary in `bin/`, `config/mcp.json.template`, or `docs/oracle-guides/` is missing, stop and report an incomplete release archive.

---

## Step 1 — Run unattended install and register harnesses

`ukar-install` copies the full self-contained bundle to the permanent canonical directory `~/.ukar/install` (`%USERPROFILE%\.ukar\install` on Windows), installs missing prerequisites, initializes `~/.ukar/env`, runs migrations, and registers clients.

**macOS / Linux (Option A — Homebrew):**

```bash
ukar-install --yes --cli all --ai-provider auto
```

**macOS / Linux (Option B — Release Archive):**

```bash
"${UKAR_SRC}/bin/ukar-install" --yes --cli all --ai-provider auto
```

**Windows (PowerShell — Option B):**

```powershell
& "$env:UKAR_SRC\bin\ukar-install.exe" --yes --cli all --ai-provider auto
```

Set `UKAR_HOME="$HOME/.ukar/install"` (on Windows: `$env:UKAR_HOME = "$env:USERPROFILE\.ukar\install"`).
Verify the relocated bundle exists:

```bash
ls "$HOME/.ukar/install/bin" "$HOME/.ukar/install/config" "$HOME/.ukar/install/scripts/register-all.js"
```

Register all 6 AI harnesses (**Grok Build / Grok Bots**, Claude Code, OpenCode, Codex, Antigravity, Cursor) over Streamable HTTP with zero global `UKAR_WORKSPACE_ID` pin:

```bash
# Replace <harness> with: grok | claude | opencode | codex | antigravity | cursor | all
node "$HOME/.ukar/install/scripts/register-all.js" --dry-run --harness <harness> --transport http
node "$HOME/.ukar/install/scripts/register-all.js" --harness <harness> --transport http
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
If you are using a BYO remote PostgreSQL instance (see Step 4 optional section), skip local service checks.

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
UKAR_DB_URL="postgres://ukar@localhost/ukar" "$HOME/.ukar/install/bin/ukar-migrate" up

# Windows (PowerShell)
$env:UKAR_DB_URL = "postgres://ukar:ukar@localhost/ukar"
& "$env:USERPROFILE\.ukar\install\bin\ukar-migrate.exe" up
```

Expected result: migrations succeed or print `No migrations to apply`.

### Optional: BYO Remote PostgreSQL (Neon, Supabase, Aiven, Railway, Custom)

Connect multiple machines to a user-owned remote PostgreSQL instance without local PostgreSQL:

```bash
"$HOME/.ukar/install/bin/ukar-cli" db presets
printf '%s\n' "$REMOTE_DSN" | "$HOME/.ukar/install/bin/ukar-cli" db configure \
  --provider neon --dsn-stdin --direct-dsn-env REMOTE_DIRECT_DSN --max-conns 5
"$HOME/.ukar/install/bin/ukar-cli" db bind-workspace --workspace <WS_ID> --dir <local-abs-path> --git-root <local-abs-path>
"$HOME/.ukar/install/bin/ukar-cli" db validate
```

Optional Split DB mode: set `UKAR_INDEX_PG_DSN` to a local PostgreSQL instance so Kanban/Roadmap/Ontology/KB/Tips/A2A stay on the remote control plane while DomainMap AST and `pgvector` embeddings remain local.

---

## Step 5 — Configure AI providers (`ai-providers.yaml`) and per-role routing

Ukar contains zero hardcoded provider or model literals in Go code.
Role models resolve from `~/.ukar/ai-providers.yaml` (or `~/.ukar/install/config/ai-providers.yaml`, or `UKAR_AI_PROVIDERS_PATH`).
Ukar supports **heterogeneous per-role routing** across all 9 roles (`simple`, `triage`, `file_query`, `grooming`, `reasoning`, `summary`, `guide_factory`, `antagonist`, `embed`).

Run offline before `ukar-core` starts (pure JSON output):

```bash
CLI="$HOME/.ukar/install/bin/ukar-cli"

# 1. Discover available providers, wire protocols, CLI binaries, and env status
"$CLI" ai providers

# 2. Configure heterogeneous per-role routing (adjust provider:model pairs to host availability)
"$CLI" ai configure \
  --default-provider opencode-api \
  --role simple=opencode-api:kimi-k2.5 \
  --role triage=opencode-api:kimi-k2.5 \
  --role reasoning=opencode-api:claude-sonnet-4-5,think=false \
  --role grooming=opencode-api:claude-sonnet-4-5,think=false \
  --role summary=opencode-api:claude-sonnet-4-5,think=false \
  --role guide_factory=opencode-api:claude-sonnet-4-5,think=false \
  --role antagonist=grok-bot:grok-4 \
  --role file_query=antigravity:default \
  --role embed=ollama-cloud:embeddinggemma

# 3. Store API keys safely in ~/.ukar/env (mode 0600 — NEVER put literal keys in YAML)
printf '%s\n' "$OPENCODE_API_KEY" | "$CLI" ai set-key --provider opencode-api --api-key-stdin
printf '%s\n' "$XAI_API_KEY"      | "$CLI" ai set-key --provider grok-bot --api-key-stdin
printf '%s\n' "$OLLAMA_API_KEY"   | "$CLI" ai set-key --provider ollama-cloud --api-key-stdin

# 4. Validate schema, all 9 roles, and provider readiness (exit 0 = ready)
"$CLI" ai validate
```

Supported providers:
- **Local (only when GPU or >24 GB RAM):** `ollama`, `magnitude`
- **Harness CLI (no API key):** `antigravity` (`agy`), `grok-build` (`grok`), `opencode-cli` (`opencode`), `claude-cli` (`claude`)
- **API key (native protocol):** `ollama-cloud` (`OLLAMA_API_KEY`), `opencode-api` (`OPENCODE_API_KEY`), `grok-bot` (`XAI_API_KEY`), `gemini-api` (`GEMINI_API_KEY`), `openrouter` (`OPENROUTER_API_KEY`)

Rules for LLM agents:
- Never set global `UKAR_AI_PROVIDER` in `~/.ukar/env` when using heterogeneous per-role routing.
- Never write literal API keys in YAML. Always use `api_key_env` and `ukar-cli ai set-key --api-key-stdin`.
- Never bind `roles.embed` to a `cli_headless` or chat-only provider.
- Do not pull local Ollama models on no-GPU / `<= 24 GB` RAM hosts.

---

## Step 6 — Verify optional tools (`tipiti`, `tlc-rs`, `parabok`)

Missing optional binaries emit a warning only and do not block install:

```bash
tipiti --version
tlc-rs --version
parabok --version
```

Install on macOS / Linux via Homebrew if needed:

```bash
brew install samuraisatoshi/tap/tipiti
brew install samuraisatoshi/tap/tlc-rs
brew install samuraisatoshi/tap/parabok
```

---

## Step 7 — Verify MCP registration and zero dangling hooks

```bash
"$HOME/.ukar/install/bin/ukar-install" --doctor
```

Check that no Claude Code hook points to a missing file (if using Claude Code):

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

Expected result: no `DANGLING:` output.

---

## Step 8 — Start `ukar-core` and verify healthcheck

Install and start the background service (preferred):

```bash
node "$HOME/.ukar/install/scripts/install-service.js" --install
```

Or run directly:

```bash
# macOS / Linux
bash "$HOME/.ukar/install/scripts/start-ukar.sh"

# Windows
& "$env:USERPROFILE\.ukar\install\scripts\start-ukar.bat"
```

Wait 3 seconds, then check `GET /tools/healthcheck`:

```bash
# macOS / Linux
curl -fsS http://127.0.0.1:6583/tools/healthcheck

# Windows (PowerShell)
Invoke-RestMethod http://127.0.0.1:6583/tools/healthcheck
```

Verify `components.daemon.status`, `components.pg.status`, `components.broker.status`, and `components.ai_provider.status` are `"ok"`.

---

## Step 9 — Bootstrap and reindex Oracle (REQUIRED on install AND upgrade)

`ukar-core` skips boot-time Oracle auto-indexing when the Oracle namespace already has chunks.
Run an explicit reindex on every install and upgrade to load all guides from `~/.ukar/install/docs/oracle-guides/`:

```bash
AUTH_ARGS=()
if [ -n "${UKAR_API_TOKEN:-}" ]; then
  AUTH_ARGS=(-H "Authorization: Bearer ${UKAR_API_TOKEN}")
fi

curl -fsS -X POST "${AUTH_ARGS[@]}" http://127.0.0.1:6583/tools/oracle.reindex

for i in $(seq 1 60); do
  RESP=$(curl -fsS "${AUTH_ARGS[@]}" http://127.0.0.1:6583/tools/oracle.reindex-status)
  echo "$RESP"
  echo "$RESP" | grep -q '"running":false' && break
  sleep 2
done

curl -fsS -X POST "${AUTH_ARGS[@]}" \
  -H "Content-Type: application/json" \
  -d '{"intent":"how to export and import a workspace between computers using tipiti and nfsv3"}' \
  http://127.0.0.1:6583/tools/oracle.consult
```

Expected result: `running: false`, no `last_error`, `indexed_files > 0`, and `covered: true` for `workspace-portability`.

---

## Step 10 — Import a transferred workspace `.tipiti` archive (OPTIONAL)

```bash
"$HOME/.ukar/install/bin/ukar-cli" workspace import \
  --archive /absolute/path/to/workspace.tipiti \
  --target-dir /absolute/path/to/target/project
```

Rules:
- Never extract a `.tipiti` archive manually before import.
- Never run OS `mount_nfs` manually; `ukar-core` uses `tipiti mount --serve-only` over loopback NFSv3.
- Always pass absolute paths.
- Import an `orchestrator` parent workspace before its child `component` workspaces.

### Optional: MANS Episodic Memory Sidecar

Add to `~/.ukar/env` to enable opt-in, fail-open episodic memory (`150 ms` recall ceiling):

```bash
UKAR_EPISODIC_MEMORY_PLUGIN=mans
UKAR_MANS_HTTP_URL=http://127.0.0.1:8788
```

---

## Step 11 — Reconnect MCP sessions and report result

`ukar-core` advertises `tools.listChanged: false`, so restart or reconnect every active agent session after install or upgrade.
Then print:

```text
Ukar is installed, bootstrapped, and running (zero git clone).

  Install:   ~/.ukar/install
  Core:      http://127.0.0.1:6583 (verified via /tools/healthcheck)
  CLI:       ~/.ukar/install/bin/ukar-cli
  AI config: ~/.ukar/ai-providers.yaml
  Oracle:    reindexed and verified
  Tipiti:    <ok | not installed>
  Harnesses: <registered harnesses>

Restart or reconnect active agent sessions to load the latest MCP tool list.
```

---

## Error handling rules for LLM agents

- Any non-zero exit code is a failure. Stop and report the exact step and error output.
- Do not suppress errors or retry silently.
- Do not fall back to `git clone` of `samuraisatoshi/ukar`.
- If a `sudo` step requires a password, pause and ask the human user to run it manually.
