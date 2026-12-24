# Ukar Installation Guide

> For the standard install flow, see `docs/Install.md`.
> Download the release archive and run the `ukar-install` TUI wizard.
> This guide covers manual step-by-step control for the same pre-compiled binary package.

Ukar ships as a pre-compiled binary package. You do not need a build step.
This guide explains how to install runtime dependencies on each supported platform.

---

## Contents of the distribution package

```
ukar/
├── bin/
│   ├── ukar-install       # TUI install wizard — run this first
│   ├── ukar-core          # Main server (macOS/Linux) or ukar-core.exe (Windows)
│   └── ukar-migrate       # Database migration runner
├── mcp/
│   ├── ukar-kanban.js     # MCP server — kanban
│   ├── ukar-code.js       # MCP server — code, files, ontology, and formal-spec
│   ├── ukar-infra.js      # MCP server — infrastructure
│   ├── ukar-data.js       # MCP server — data, RAG, and Oracle
│   ├── ukar-security.js   # MCP server — security and RBAC
│   ├── ukar-workspace.js  # MCP server — workspace and memory
│   ├── ukar-system.js     # MCP server — execution and ops
│   └── ukar-core-lean.js  # Consolidated single-server profile
├── config/
│   ├── ukar.yaml          # Ukar configuration (edit before first run)
│   └── mcp.json.template # MCP configuration template
├── docs/
│   └── oracle-guides/    # Operational tool guides (indexed into Oracle RAG)
└── scripts/
    ├── install-macos.sh / install-linux.sh / install.ps1
    ├── start-ukar.sh / start-ukar.bat
    ├── install-service.js
    ├── register-all.js   # Idempotent 5-harness registrar (zero global UKAR_WORKSPACE_ID)
    ├── statusline-command.sh
    ├── lib/harness-templates.js
    └── hooks/            # Governance, A2A, and RAG hooks
```

---

## Formal verification engines

Ukar uses **Spock** formal specifications (`spec/*.spock`) as its primary formal verification engine.
`tlc-rs` (TLA+) is optional for teams that also run TLA+ models.
Spock needs no Java runtime and no `tlc-rs` binary.

---

## macOS

**Requirements:** macOS 12 (Monterey) or later, Apple Silicon or Intel.

### Automated install (TUI wizard)

Run the wizard in the package. It asks for approval before it installs each dependency:

```bash
./bin/ukar-install                # Interactive wizard
./bin/ukar-install --yes          # Unattended: install all dependencies without prompts
./bin/ukar-install --cli both     # Register Claude Code and OpenCode
```

The wizard first asks which CLI you use: Claude Code, OpenCode, or both.
Always select the terminal CLI, not the desktop app.
Your choice controls which CLI the wizard installs and registers.

Next, the wizard detects existing dependencies.
It installs only the items you approve:

- Git
- PostgreSQL 16 and `pgvector`
- Node.js LTS
- Selected CLI (`npm i -g @anthropic-ai/claude-code` or `opencode-ai`)
- `jq` (for statusline)
- Ollama and canonical models
- JRE 21 (optional, for TLA+)
- Background service (optional)

Then the wizard creates `~/.ukar/env` and runs database migrations.
It registers MCP servers, hooks, and the statusline.
Finally, it runs a check to confirm no entry points to a missing file.
In `--yes` mode, set the CLI with `--cli claude|opencode|both` (default `claude`).

The legacy bash installer remains in `scripts/install-macos.sh`. It installs packages via [Homebrew](https://brew.sh):

| Dependency | Version | Install method |
|---|---|---|
| PostgreSQL | 16 | `brew install postgresql@16` |
| pgvector | latest | `brew install pgvector` |
| Ollama | latest | `brew install ollama` |
| Node.js | LTS | `brew install node` |
| jq (statusline) | latest | `brew install jq` |

Canonical Ollama models: `embeddinggemma-2:latest`, `gpt-oss:20b`, `llama3.2`.

### Manual steps

```bash
# 1. Homebrew
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"

# 2. PostgreSQL 16 + pgvector
brew install postgresql@16 pgvector
brew services start postgresql@16
createuser --superuser ukar
createdb --owner=ukar ukar

# 3. Run migrations
UKAR_DB_URL="postgres://ukar@localhost/ukar" bin/ukar-migrate up

# 4. Ollama
brew install ollama
brew services start ollama
ollama pull embeddinggemma-2:latest
ollama pull gpt-oss:20b
ollama pull llama3.2

# 5. Node.js
brew install node

# 6. Optional TLA+ model checker: tlc-rs 0.3.0 or later (no Java).
#    Spock formal verification works without tlc-rs.
brew install samuraisatoshi/tap/tlc-rs      # Upgrade: brew upgrade tlc-rs
```

---

## Linux

**Requirements:** x86_64 or ARM64. Supported distributions: Ubuntu 22.04+, Debian 11+, RHEL/Fedora 9+, Arch Linux.

### Automated install (TUI)

```bash
./bin/ukar-install [--ukar-dir /path/to/ukar] [--workspace-id my-workspace]
```

The TUI detects `apt`, `dnf`, or `pacman` automatically.
The legacy bash installer remains in `scripts/install-linux.sh`.

The script detects your package manager:

| Package manager | Distributions |
|---|---|
| `apt` | Ubuntu, Debian, Mint |
| `dnf` | RHEL, Fedora, Rocky, AlmaLinux |
| `pacman` | Arch, Manjaro |

On `apt` and `dnf`, the script installs PostgreSQL 16 from the official [PGDG repository](https://www.postgresql.org/download/linux/).
The script installs Ollama with `https://ollama.ai/install.sh`.

### Manual steps

```bash
# Ubuntu/Debian example

# 1. PostgreSQL 16 + pgvector
curl -fsSL https://www.postgresql.org/media/keys/ACCC4CF8.asc \
  | sudo gpg --dearmor -o /etc/apt/trusted.gpg.d/postgresql.gpg
echo "deb https://apt.postgresql.org/pub/repos/apt $(lsb_release -cs)-pgdg main" \
  | sudo tee /etc/apt/sources.list.d/pgdg.list
sudo apt update
sudo apt install -y postgresql-16 postgresql-16-pgvector
sudo systemctl enable --now postgresql
sudo -u postgres psql -c "CREATE ROLE ukar WITH SUPERUSER LOGIN;"
sudo -u postgres createdb --owner=ukar ukar
UKAR_DB_URL="postgres://ukar@localhost/ukar" bin/ukar-migrate up

# 2. Ollama
curl -fsSL https://ollama.ai/install.sh | sh
ollama pull embeddinggemma-2:latest
ollama pull gpt-oss:20b
ollama pull llama3.2

# 3. Node.js LTS
curl -fsSL https://deb.nodesource.com/setup_lts.x | sudo -E bash -
sudo apt install -y nodejs

# 4. Optional TLA+ model checker: tlc-rs 0.3.0 or later via Homebrew on Linux.
#    Spock formal verification works without tlc-rs.
brew install samuraisatoshi/tap/tlc-rs      # Upgrade: brew upgrade tlc-rs
```

### Raspberry Pi 4/5

Ukar supports Raspberry Pi 4 and 5 with **Raspberry Pi OS 64-bit** (Debian-based, `apt` branch).
Ukar does not support 32-bit `armhf`. Use only the `linux/arm64` target.

`scripts/package.sh` builds `ukar-core`, `ukar-migrate`, and `ukar-install` for `linux/arm64` with `CGO_ENABLED=0`.
These static binaries need no `libc` dependency.
Cross-compilation produces a valid ARM `aarch64` ELF executable.

The team has not yet run `install-linux.sh --yes` end to end on real Raspberry Pi hardware.
The team has not yet confirmed the `ukar-core` healthcheck on `aarch64` hardware or QEMU.
Track this validation in `CD-INSTALL-RPI-ARM64-VALIDATE`.

RAM is the main limit on a Raspberry Pi.
`gpt-oss:20b` alone needs about 12 GB of RAM.
It does not fit well on a 4 GB or 8 GB board.
Set `OLLAMA_URL` to a remote Ollama host instead of a local install:

```bash
# Skip local Ollama during install-linux.sh (answer "n" to the Ollama prompt).
# Or omit --yes and decline local Ollama. Then start ukar-core:
export OLLAMA_URL="http://<remote-host-with-ollama>:11434"
./scripts/start-ukar.sh
```

`start-ukar.sh` supports this override with configuration only. No code change is necessary.

---

## Windows

**Requirements:** Windows 10 22H2 or later, x86_64. Run PowerShell as Administrator.

### Automated install (TUI wizard)

Run the wizard in the package. It asks for approval before it installs each dependency:

```powershell
.\bin\ukar-install.exe          # Interactive wizard
.\bin\ukar-install.exe --yes    # Unattended: install all dependencies without prompts
```

The wizard first asks which CLI you use: Claude Code, OpenCode, or both.
Select the terminal CLI, not the desktop app.

Next, the wizard detects existing dependencies and installs the items you approve:

- Git
- PostgreSQL 16 and `pgvector`
- Node.js LTS
- Selected CLI via `npm i -g`
- Ollama and canonical models
- JRE (optional, for TLA+)
- Background service (optional)

Then the wizard runs migrations and registers MCP servers in `%USERPROFILE%\.claude.json`.
Finally, it runs the final verification check.
In `--yes` mode, set the CLI with `--cli claude|opencode|both` (default `claude`).

**Low-resource hardware (16 GB RAM or less, no dedicated GPU):**
The wizard detects this condition before it installs Ollama.
It offers Ollama Cloud (`gpt-oss:20b` in the cloud with an API key).
It also offers to skip local Ollama completely.
When you skip local Ollama, local LLM features fall back to headless Claude CLI.
In `--yes` mode without Ollama Cloud credentials, the wizard skips local Ollama and prints a warning.
See `docs/oracle-guides/ollama-cloud.md`.

Fallback script (run PowerShell as Administrator):

```powershell
Set-ExecutionPolicy RemoteSigned -Scope CurrentUser
.\scripts\install.ps1 [-UkarDir C:\path\to\ukar] [-WorkspaceId my-workspace]
```

The script prefers `winget` (built into Windows 10 or later).
If `winget` is missing, the script falls back to [Chocolatey](https://chocolatey.org).
If both tools are missing, the script installs Chocolatey automatically.

| Dependency | winget ID | choco ID |
|---|---|---|
| PostgreSQL 16 | `PostgreSQL.PostgreSQL.16` | `postgresql16` |
| pgvector | GitHub zip release | — |
| Ollama | `Ollama.Ollama` | `ollama` |
| Node.js LTS | `OpenJS.NodeJS.LTS` | `nodejs-lts` |
| tlc-rs (optional TLA+) | No Windows build: set `UKAR_TLC_RS_BIN` | — |

### Manual steps

```powershell
# 1. PostgreSQL 16
winget install --id PostgreSQL.PostgreSQL.16 -e

# 2. pgvector (download from GitHub releases)
#    https://github.com/pgvector/pgvector/releases — choose the pg16 Windows zip
#    Extract lib/ and share/ into C:\Program Files\PostgreSQL\16\

# 3. Create database
$env:PGPASSWORD = "postgres"
psql -U postgres -c "CREATE ROLE ukar WITH SUPERUSER LOGIN PASSWORD 'ukar';"
createdb -U postgres --owner=ukar ukar
$env:UKAR_DB_URL = "postgres://ukar:ukar@localhost/ukar"
.\bin\ukar-migrate.exe up

# 4. Ollama
winget install --id Ollama.Ollama -e
ollama pull embeddinggemma-2:latest
ollama pull gpt-oss:20b
ollama pull llama3.2

# 5. Node.js LTS
winget install --id OpenJS.NodeJS.LTS -e

# 6. Optional TLA+ model checker: tlc-rs has no Windows build (macOS/Linux Homebrew only).
#    Spock formal verification works without tlc-rs.
#    TLA+ model checking stays off unless UKAR_TLC_RS_BIN points to tlc-rs.exe (0.3.0 or later).
```

---

## Container (Docker/Podman)

This is the fifth install method alongside macOS, Linux, and Windows.
It packages `ukar-core`, PostgreSQL with `pgvector`, and Ollama in one stack.
It supports both **Docker** and **Podman** with standard Compose Spec syntax.

**Inside the container:** `ukar-core`, PostgreSQL with `pgvector`, and Ollama.
**On the host:** Claude Code CLI or OpenCode CLI and their MCP configs (`~/.claude.json` or `~/.config/opencode/opencode.json`).
Those configs connect to the `ukar-core` port that the container exposes.

```bash
cp packaging/docker/.env.example packaging/docker/.env
# Edit packaging/docker/.env and set UKAR_API_TOKEN with: openssl rand -hex 32

docker compose -f packaging/docker/docker-compose.yml --env-file packaging/docker/.env up -d
# Or
podman-compose -f packaging/docker/docker-compose.yml --env-file packaging/docker/.env up -d
```

**Why `UKAR_API_TOKEN` is mandatory here:**
Inside the container, `ukar-core` must bind to `0.0.0.0` so the published port works.
The security guard in `internal/infra/httpapi` blocks a non-loopback bind without `UKAR_API_TOKEN`.
On a native install, `ukar-core` binds to `127.0.0.1`, so `UKAR_API_TOKEN` is optional.

After the stack starts, set the same token in each `ukar-*` entry in `~/.claude.json` or `opencode.json`:

```json
{
  "mcpServers": {
    "ukar-code": {
      "command": "node",
      "args": ["/path/to/repo/mcp/ukar-code.js"],
      "env": { "UKAR_API_TOKEN": "same-token-from-.env" }
    }
  }
}
```

If port `6583` is already in use on the host, set `UKAR_HOST_PORT` in `packaging/docker/.env` to another port.

**Known limits:**
The container image omits the optional `tlc-rs` binary for TLA+ model checking.
Spock formal verification remains available without `tlc-rs`.
To enable TLA+, use a native install or mount `tlc-rs` 0.3.0+ and set `UKAR_TLC_RS_BIN`.
Named volumes (`ukar-postgres-data`, `ukar-ollama-data`, `ukar-workspace-data`, `ukar-runtime-data`) keep data across restarts.

---

## Post-install: register MCP servers across 5 harnesses

Use `scripts/register-all.js` to register Ukar idempotently across all 5 harnesses:

- Claude Code (`claude`)
- Codex (`codex`)
- Antigravity (`antigravity`)
- OpenCode (`opencode`)
- Grok Build (`grok`)

The script never writes a global `UKAR_WORKSPACE_ID` into any harness config.
Multi-workspace machines resolve each workspace dynamically.

Run a dry run first, then apply the registration:

```bash
node scripts/register-all.js --dry-run --harness all --profile split --local-provider magnitude
node scripts/register-all.js --harness all --profile split --local-provider magnitude
```

**Options:**

- `--harness`: `claude`, `codex`, `antigravity`, `opencode`, `grok`, or `all`.
- `--profile`: `split` (7 focused `ukar-*` servers) or `core` (single `ukar-core-lean` server).
- `--local-provider`: `none`, `magnitude`, or `ollama`.

The `bin/ukar-install` wizard and platform install scripts also register Claude Code defaults automatically:

- **MCP servers** -> `~/.claude.json` (global Claude Code config)
- **Hooks** -> `~/.claude/settings.json` (only hooks whose files exist in the package)
- **Statusline** -> `~/.claude/settings.json` (macOS/Linux only; requires `jq`)

For manual Claude Code registration, replace `{{UKAR_DIR}}` and `{{WORKSPACE_ID}}` in `config/mcp.json.template`.
Then merge the `mcpServers` block into `~/.claude.json`.
Restart each harness CLI after registration.

---

## Start Ukar

```bash
# macOS / Linux
bash scripts/start-ukar.sh

# Windows
.\scripts\start-ukar.bat
```

Ukar Core listens on `http://127.0.0.1:6583` by default.

---

## Troubleshooting

| Symptom | Fix |
|---|---|
| `psql: command not found` | Add PostgreSQL `bin` to `PATH`: `export PATH="/opt/homebrew/opt/postgresql@16/bin:$PATH"` |
| Ollama models not found | Run `ollama list` to check. Pull missing models with `ollama pull <model>`. |
| `ukar-migrate: no such file` | Check that `bin/ukar-migrate` exists. Run `chmod +x bin/ukar-migrate`. |
| MCP servers not visible in Claude Code | Restart Claude Code after install. Check that `~/.claude.json` contains the `mcpServers` entries. |
| Windows: execution policy error | Run `Set-ExecutionPolicy RemoteSigned -Scope CurrentUser` in PowerShell. |

---

## Corporate install (no npm)

Use this method if your team has no access to the npm registry.
Use it also if you prefer not to install Node.js only to download Ukar.

The Azure DevOps pipeline (`azure-pipelines.yml`) publishes release packages on every `v*` tag.
The packages live in GCP Artifact Registry (`ukar-releases`, project `legacy-sandbox-project`, region `us-central1`).
IAM restricts read access to corporate Google accounts (`example.com` or `example-org.com`).
This flow uses no PAT and no Azure Artifacts feed. The organization does not license Azure Artifacts.

> **Prerequisite:** Install the `gcloud` CLI and run `gcloud auth login` with your corporate account.

---

### Windows (PowerShell) — no npm

```powershell
gcloud auth login
gcloud artifacts generic download `
  --project=legacy-sandbox-project --location=us-central1 --repository=ukar-releases `
  --package=ukar --version=<version> --destination="$env:TEMP\ukar-install" `
  --name=ukar-<version>-windows.zip

Expand-Archive "$env:TEMP\ukar-install\ukar-*.zip" -DestinationPath "$env:LOCALAPPDATA\ukar"
Set-ExecutionPolicy RemoteSigned -Scope CurrentUser
& "$env:LOCALAPPDATA\ukar\bin\ukar-install.exe"
```

---

### macOS / Linux — no npm

```bash
gcloud auth login
gcloud artifacts generic download \
  --project=legacy-sandbox-project --location=us-central1 --repository=ukar-releases \
  --package=ukar --version=<version> --destination=~/ukar-install \
  --name=ukar-<version>-<label>.tar.gz   # For example: mac-apple-silicon, linux-x86_64

# Extract and install
cd ~/ukar-install
tar xzf ukar-*.tar.gz
./bin/ukar-install   # Or run scripts/install-macos.sh / scripts/install-linux.sh (legacy bash)
```

---

### Verify Ukar configuration

After install, confirm that the MCP servers appear in `~/.claude.json`:

```bash
# Lists ukar-kanban, ukar-workspace, ukar-system, ukar-code, ukar-data, ukar-infra, and ukar-security
grep -c "ukar-" ~/.claude.json                      # macOS/Linux
findstr /c:"ukar-" "%USERPROFILE%\.claude.json"     # Windows
```

If the command returns `0`, run the wizard again:

```bash
./bin/ukar-install        # macOS/Linux
.\bin\ukar-install.exe    # Windows
```

---

### Verify installed version

```bash
bin/ukar-core --version          # macOS/Linux
.\bin\ukar-core.exe --version    # Windows
bin/ukar-install --version       # Show the installer version
```

---

## For maintainers — build and release

> This section applies to maintainers who publish new Ukar versions.

Release publication runs automatically when you push a `v*` tag to the repository.
The Azure DevOps pipeline (`azure-pipelines.yml` at the repo root) builds archives via `scripts/package.sh`.
It publishes those archives to GCP Artifact Registry (`ukar-releases`, project `legacy-sandbox-project`).
Authentication uses Workload Identity Federation with no long-lived credentials.

To package locally without publishing (for tests or validation):

```bash
bash scripts/package.sh --version vX.Y.Z
```

The script writes archives to `dist/release/` as `ukar-{VERSION}-{os}-{arch}.tar.gz` or `.zip` with `SHA256SUMS`.

`make deploy` and `scripts/deploy.sh` (manual `az artifacts universal publish`) are legacy scripts.
The organization does not license Azure Artifacts, so those scripts do not work.
Do not use them. Removing them is a separate code task outside this guide.
