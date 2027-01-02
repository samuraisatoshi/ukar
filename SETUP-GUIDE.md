# Ukar Setup Guide & Platform Fixes

This guide walks you through setting up **Ukar** after installation, configuring PostgreSQL and AI providers on **macOS**, **Linux**, and **Windows**, and fixing the most common environment issues.

> **Fastest path:** Run `ukar-install` first (see [INSTALL.md](INSTALL.md) or [INSTALL_LLM.md](INSTALL_LLM.md)).
> The wizard detects your OS, sets up PostgreSQL 16 + `pgvector` (or connects to a remote database), and configures AI providers automatically.
> Use this guide when installing manually, running custom setups, or fixing platform-specific errors.

---

## 1. Prerequisites & First Check

Before troubleshooting anything, run the built-in doctor:

```bash
ukar-install --doctor
# If not on PATH:
~/.ukar/install/bin/ukar-install --doctor
```

What Ukar needs to run:
- **AI coding harness (installed by you):** Ukar never installs `claude`, `opencode`, `agy`, `codex`, `cursor`, or `grok`. Install your preferred harness first — Ukar only connects MCP servers, hooks, and skills to it.
- **Database:** PostgreSQL 16 with `pgvector` (local **or** bring-your-own remote Postgres).
- **AI Providers:** Any combination of Harness CLIs (`agy`, `opencode`, `grok`, `claude`), API-key providers (`ollama-cloud`, `opencode-api`, `grok-bot`, `gemini-api`, `openrouter`), or local **Ollama** / **Magnitude**. Local GPU is **not** required.
- **Port:** `127.0.0.1:6583` (configurable via `UKAR_ADDR`).

---

## 2. Platform Setup

### macOS (Apple Silicon & Intel)

1. **Install binaries:**
   ```bash
   brew tap samuraisatoshi/tap
   brew trust samuraisatoshi/tap/ukar   # Homebrew 6+
   brew install samuraisatoshi/tap/ukar
   ukar-install
   ```
   *(Or via Conda/Mamba/Pixi: `conda install -c https://prefix.dev/samuraisatoshi/tap ukar && ukar-install`.)*
2. **Manual PostgreSQL 18 + `pgvector` (Homebrew `pgvector 1.0.0` supports `@18` and `@19`):**
   ```bash
   brew install postgresql@18 pgvector
   export PATH="/opt/homebrew/opt/postgresql@18/bin:$PATH"   # Intel Macs: /usr/local/opt/postgresql@18/bin
   brew services start postgresql@18
   createuser --createdb ukar
   psql postgres -c "ALTER ROLE ukar SUPERUSER;"
   createdb --owner=ukar ukar
   ```
3. **Run migrations:**
   ```bash
   export UKAR_PG_DSN="postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
   ukar-migrate up
   ```

### Linux (Debian/Ubuntu)

1. **Install binaries:** via Homebrew (`brew install samuraisatoshi/tap/ukar`), Conda (`conda install -c https://prefix.dev/samuraisatoshi/tap ukar`), or the `linux-x86_64` / `linux-arm64` archive from [Releases](https://github.com/samuraisatoshi/ukar/releases/latest).
2. **Manual PostgreSQL 16 + `pgvector`:**
   ```bash
   sudo apt update && sudo apt install -y postgresql-16 postgresql-16-pgvector
   sudo systemctl enable --now postgresql
   sudo -u postgres psql -c "CREATE USER ukar WITH PASSWORD 'ukar';"
   sudo -u postgres psql -c "ALTER USER ukar SUPERUSER;"
   sudo -u postgres createdb --owner=ukar ukar
   ```
3. **Run migrations:**
   ```bash
   export UKAR_PG_DSN="postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
   ~/.ukar/install/bin/ukar-migrate up
   ```

### Linux (RHEL / Fedora)

```bash
sudo dnf install -y postgresql16-server postgresql16-contrib
sudo postgresql-16-setup --initdb
sudo systemctl enable --now postgresql-16
```
Install `pgvector` from distribution packages or build it against `postgresql16-devel`, then create the `ukar` user/database and run `ukar-migrate up`.

### Windows (10 / 11)

1. **Install binaries:**
   - **Conda / Mamba / Pixi (recommended on Windows):**
     ```powershell
     conda install -c https://prefix.dev/samuraisatoshi/tap ukar
     ukar-install
     ```
   - **Or prebuilt zip:** Download `ukar-<version>-windows.zip` from [Releases](https://github.com/samuraisatoshi/ukar/releases/latest), verify `SHA256SUMS`, extract, and run `.\bin\ukar-install.exe`.
2. **Manual PostgreSQL 16 + `pgvector`:**
   ```powershell
   winget install PostgreSQL.PostgreSQL.16
   & "C:\Program Files\PostgreSQL\16\bin\psql.exe" -U postgres -c "CREATE DATABASE ukar;"
   & "C:\Program Files\PostgreSQL\16\bin\psql.exe" -U postgres -d ukar -c "CREATE EXTENSION IF NOT EXISTS vector;"
   $env:UKAR_PG_DSN = "host=localhost port=5432 dbname=ukar user=postgres password=<your-pg-password> sslmode=disable"
   & "$env:USERPROFILE\.ukar\install\bin\ukar-migrate.exe" up
   ```

---

## 3. Database Option B — BYO Remote PostgreSQL

Skip local PostgreSQL completely if you prefer a managed/remote Postgres instance with `pgvector`:

```bash
ukar-cli db presets
```

Supply your own connection string as `UKAR_PG_DSN` (must support the `vector` extension) and run `ukar-migrate up`.

---

## 4. Configure AI Providers (GPU & No-GPU Machines)

Ukar does **not** require local Ollama or Magnitude. Each of the 9 task roles can use a different provider and model in `~/.ukar/ai-providers.yaml`.

- **No-GPU / <= 24 GB RAM (or <= 16 GB Apple Silicon):** Skip local Ollama completely and mix Harness CLIs (`agy`, `opencode`, `grok`, `claude`) with API-key providers (`ollama-cloud`, `opencode-api`, `grok-bot`, `gemini-api`, `openrouter`).
- **Local GPU / high RAM:** Optionally run local Ollama or Magnitude with zero API keys.

```bash
# Inspect detected CLIs, protocols, and key status
ukar-cli ai providers

# Example: mix providers/models per role (never store API keys in YAML)
ukar-cli ai configure \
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

printf '%s\n' "$OPENCODE_API_KEY" | ukar-cli ai set-key --provider opencode-api --api-key-stdin
printf '%s\n' "$XAI_API_KEY"      | ukar-cli ai set-key --provider grok-bot --api-key-stdin
printf '%s\n' "$OLLAMA_API_KEY"   | ukar-cli ai set-key --provider ollama-cloud --api-key-stdin

ukar-cli ai validate
```

For full multi-provider and swarm recipes, see [docs/Agent-Swarms-Guide.md](docs/Agent-Swarms-Guide.md).

---

## 5. Verify Your Setup

```bash
psql "$UKAR_PG_DSN" -c "SELECT version(); SELECT * FROM pg_extension WHERE extname = 'vector';"
ukar-cli ai validate
curl -sf http://127.0.0.1:6583/healthz && echo "OK"
```

Open **Mission Control** at `http://127.0.0.1:6583/web/` (see [docs/Mission-Control.md](docs/Mission-Control.md)).

---

## 6. Platform Fixes & Troubleshooting

| Platform | Symptom / Error | Exact Fix |
| --- | --- | --- |
| **All** | `ukar-core: command not found` | Add `~/.ukar/install/bin` (macOS/Linux) or `%USERPROFILE%\.ukar\install\bin` (Windows) to `PATH`, or reinstall via Homebrew/Conda. |
| **All** | Port `6583` already in use | Check running process (`lsof -i :6583` on macOS/Linux, `netstat -ano \| findstr 6583` on Windows). Stop the duplicate or set a different `UKAR_ADDR`. |
| **All** | `HTTP 403: workspace X is not authorized to operate on workspace Y` | Remove any global `UKAR_WORKSPACE_ID` from harness configs and shell profiles, then start your harness inside the target project folder (see [docs/Harness-Setup.md](docs/Harness-Setup.md)). |
| **All** | Per-role AI config ignored (always uses one provider) | Remove stale `UKAR_AI_PROVIDER=` lines from `~/.ukar/env`, then run `ukar-cli ai validate`. |
| **All** | `roles.embed` fails on `cli_headless`, `grok-bot`, or `opencode-api` | Assign `roles.embed` to an embedding-capable provider: `ollama`, `ollama-cloud`, `gemini-api`, or `openai_compat`. |
| **All** | `ukar-install` warns about missing `config/mcp.json.template` | Upgrade via `brew upgrade samuraisatoshi/tap/ukar` or `conda update ukar`, or re-run `ukar-install` from a complete release bundle. |
| **macOS** | `pgvector` missing on `postgresql@17` / `@16` (`pgvector 1.0.0` supports `@18` and `@19`) | Stop the older service (`brew services stop postgresql@17`), then run `brew upgrade samuraisatoshi/tap/ukar && ukar-install` (or `brew install postgresql@18 pgvector && brew services start postgresql@18`). If you must keep an older major, compile `pgvector` against its `pg_config`. |
| **macOS** | Intel Mac cannot find `/opt/homebrew/...` | Homebrew on Intel uses `/usr/local/opt/postgresql@18/bin` instead of `/opt/homebrew/opt/postgresql@18/bin`. |
| **Linux** | `FATAL: Peer authentication failed for user "ukar"` | Set a password for `ukar` (`sudo -u postgres psql -c "ALTER USER ukar WITH PASSWORD 'ukar';"`), ensure `pg_hba.conf` allows `scram-sha-256`/`md5` on `127.0.0.1/32`, and reload PostgreSQL. |
| **Linux** | `extension "vector" is not available` | Install `postgresql-16-pgvector` (Debian/Ubuntu) or build `pgvector` against your installed `pg_config`. |
| **Windows** | PowerShell blocks script execution | Run in a user shell: `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned`. |
| **Windows** | Conda bundle location / path errors | Conda installs Ukar under `%PREFIX%\Library\libexec\ukar` and binaries under `%PREFIX%\Library\bin`. Never delete the Conda environment during upgrades. |
| **Windows** | Legacy `ukar-install` warns about missing Node/npm | Run `node --version`. Install Node.js 20+ if you plan to run `register-all.js` or stdio fallback wrappers. |
| **macOS / Linux** | `Warning: The following taps are not trusted: samuraisatoshi/tap` / `Skipping samuraisatoshi/tap/ukar because it is not trusted` | Homebrew 6+ requires explicit tap trust: run `brew trust samuraisatoshi/tap/ukar` (or `brew trust samuraisatoshi/tap` if also installing `tipiti`, `parabok`, or `tlc-rs`). Verify with `brew tap-info samuraisatoshi/tap`. |

---

## 7. Data Persistence & Backups

| OS | Default PostgreSQL 16 Data Directory |
| --- | --- |
| macOS (Homebrew) | `/opt/homebrew/var/postgresql@16` (Intel: `/usr/local/var/postgresql@16`) |
| Linux (apt) | `/var/lib/postgresql/16/main` |
| Linux (dnf) | `/var/lib/pgsql/16/data` |
| Windows | `C:\Program Files\PostgreSQL\16\data` |

Quick backup:
```bash
pg_dump "$UKAR_PG_DSN" > ukar_backup_$(date +%Y%m%d).sql
```

For portable workspace export/import (including Vault docs) without unpacking dumps to disk, see [docs/Workspace-Portability.md](docs/Workspace-Portability.md).

---

## 8. Key Environment Variables

| Variable | Required | Description |
| --- | --- | --- |
| `UKAR_PG_DSN` | Yes | PostgreSQL connection string (`pgvector` required) |
| `UKAR_API_TOKEN` | Non-loopback | Bearer token for remote HTTP API access |
| `UKAR_ADDR` | No | Server bind address (default `127.0.0.1:6583`) |
| `UKAR_AI_PROVIDERS_PATH` | No | Custom path to `ai-providers.yaml` |
| `UKAR_SWARM_MAX_LOCAL` | No | Max concurrent local Ollama/Magnitude workers (default `2`) |
| `VAULT_BASE_PATH` | No | Optional fallback path to the Obsidian vault root |
| `UKAR_EPISODIC_MEMORY_PLUGIN` | No | Set to `mans` to enable optional collective episodic memory |

---

## Next Steps

1. Open the **Mission Control** web console (`http://127.0.0.1:6583/web/`): [docs/Mission-Control.md](docs/Mission-Control.md)
2. Connect your editor/CLI harnesses safely: [docs/Harness-Setup.md](docs/Harness-Setup.md)
3. Learn daily `"mcp ukar <request>"` prompts: [docs/User-Best-Practices.md](docs/User-Best-Practices.md)
4. Stop wasting context tokens on auto-compaction: [docs/Context-Memory-Economy.md](docs/Context-Memory-Economy.md)
5. Run parallel agents and swarms: [docs/Agent-Swarms-Guide.md](docs/Agent-Swarms-Guide.md)

*(Contributors migrating from legacy SQLite checkouts: `go run ./cmd/ukar-migrate-ukar/... --dry-run` is available from source only.)*
