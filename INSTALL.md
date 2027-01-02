# Ukar Installation Guide

Ukar ships as pre-compiled binaries via **Homebrew** and **GitHub Releases**.
You do **not** need to run `git clone` to install or upgrade Ukar.

For autonomous agent execution, see [`INSTALL_LLM.md`](INSTALL_LLM.md).
For detailed runtime behavior (multi-workspace resolution, edit gates, OpenCode V2, Gatekeeper), see [`docs/Install.md`](docs/Install.md).
For manual PostgreSQL 16 + `pgvector` setup, see [`SETUP-GUIDE.md`](SETUP-GUIDE.md).

---

## Path 1 — Homebrew (Recommended for macOS & Linux)

```bash
brew tap samuraisatoshi/tap
brew trust samuraisatoshi/tap/ukar   # Homebrew 6+ (or: brew trust samuraisatoshi/tap for the whole tap)
brew install samuraisatoshi/tap/ukar
ukar-install
```

Unattended setup:

```bash
ukar-install --yes --cli all
```

`brew install` places the full self-contained bundle under Homebrew's `libexec` directory and links `ukar-core`, `ukar-migrate`, `ukar-install`, and `ukar-cli` into `PATH`.
When you run `ukar-install`, it copies the bundle to `~/.ukar/install`, checks prerequisites, runs migrations, registers MCP clients and hooks, and installs the background service.
It never asks to delete the Homebrew Cellar directory.

Upgrade later with:

```bash
brew upgrade samuraisatoshi/tap/ukar
ukar-install
```

Your `~/.ukar/env` and `~/.ukar/ai-providers.yaml` files are preserved during upgrades.

---

## Path 1B — Conda / Mamba / Micromamba / Pixi (macOS, Linux, Windows)

```bash
conda install -c https://prefix.dev/samuraisatoshi/tap ukar
# Or: mamba / micromamba install -c https://prefix.dev/samuraisatoshi/tap ukar
# Or: pixi global install -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-install
```

*(If published to Anaconda.org, use `-c samuraisatoshi` instead.)*
The Conda package installs the full self-contained bundle under `$PREFIX/libexec/ukar` (`%PREFIX%\Library\libexec\ukar` on Windows) and never asks to delete the Conda environment.

---

## Path 2 — Prebuilt GitHub Release Archives (macOS, Linux, Windows)

No Homebrew and no `git clone` required.
Download the archive for your platform plus `SHA256SUMS` from:
`https://github.com/samuraisatoshi/ukar/releases/latest`

| OS | Architecture | Archive |
|---|---|---|
| macOS (Apple Silicon — M1/M2/M3/M4) | `arm64` | `ukar-<tag>-mac-apple-silicon.tar.gz` |
| macOS (Intel) | `amd64` | `ukar-<tag>-mac-intel.tar.gz` |
| Linux | `x86_64` | `ukar-<tag>-linux-x86_64.tar.gz` |
| Linux | `arm64` | `ukar-<tag>-linux-arm64.tar.gz` |
| Windows 10 22H2+ | `x86_64` | `ukar-<tag>-windows.zip` |

On macOS or Linux, run `uname -m` to check architecture (`arm64` or `x86_64`).

### Verify checksum and install (macOS / Linux)

```bash
shasum -a 256 -c SHA256SUMS --ignore-missing
tar -xzf ukar-<tag>-<platform>.tar.gz
cd ukar-<tag>-<platform>
./bin/ukar-install
```

> **macOS Gatekeeper:** If macOS blocks unsigned binaries on a direct archive download, run `xattr -dr com.apple.quarantine .` inside the extracted folder. Homebrew installs are not blocked in the same way.

### Verify checksum and install (Windows PowerShell)

```powershell
Get-FileHash ukar-<tag>-windows.zip -Algorithm SHA256
# Compare the hash with the matching line in SHA256SUMS
Expand-Archive ukar-<tag>-windows.zip -DestinationPath .
cd ukar-<tag>-windows
.\bin\ukar-install.exe
```

`ukar-install` relocates the full bundle to `~/.ukar/install` (`%USERPROFILE%\.ukar\install` on Windows) so you can safely delete the downloaded folder afterward.

### Package contents

```text
ukar-<tag>-<platform>/ (relocated to ~/.ukar/install/)
├── bin/               ukar-core · ukar-migrate · ukar-install · ukar-cli
├── mcp/               ukar-*.js (7 split MCP servers + ukar-core-lean.js)
├── config/            ukar.yaml · ai-providers.yaml · mcp.json.template
├── docs/              oracle-guides/ · Workspace-Portability.md
├── scripts/           register-all.js · install-service.js · start-ukar.*
│                      install-macos.sh · install-linux.sh · install.ps1
│                      statusline-command.sh · hooks/ · lib/
├── harness/           Compiled harness reference trees
├── .opencode/plugins/ ukar.ts (OpenCode governance plugin)
└── .ukar/commands/    Global slash commands
```

---

## Step After Install — Register Harnesses & Configure AI Providers

### Register all 6 AI harnesses (zero global `UKAR_WORKSPACE_ID` pin)

Run the registrar from `~/.ukar/install` (works from any directory, no `git clone`):

```bash
node ~/.ukar/install/scripts/register-all.js --dry-run --harness all --transport http
node ~/.ukar/install/scripts/register-all.js --harness all --transport http
```

Supported `--harness` values: `claude`, `codex`, `antigravity`, `opencode`, `cursor`, `grok`, or `all`.
Supported `--profile` values: `split` (7 focused servers) or `core` (single `ukar-core-lean` server).

### Configure AI providers (no forced local Ollama)

On hosts without a GPU or with `<= 24 GB` RAM (`<= 16 GB` unified memory on Apple Silicon), Ukar skips local Ollama automatically.
Configure heterogeneous per-role routing with `ukar-cli` (works offline before `ukar-core` starts):

```bash
ukar-cli ai providers
ukar-cli ai configure \
  --default-provider opencode-api \
  --role simple=opencode-api:kimi-k2.5 \
  --role reasoning=opencode-api:claude-sonnet-4-5,think=false \
  --role antagonist=grok-bot:grok-4 \
  --role embed=ollama-cloud:embeddinggemma
printf '%s\n' "$OPENCODE_API_KEY" | ukar-cli ai set-key --provider opencode-api --api-key-stdin
ukar-cli ai validate
```

Supported provider kinds:
- **Local (GPU or >24 GB RAM):** `ollama`, `magnitude`
- **Harness CLI (no API key):** `antigravity`, `grok-build`, `opencode-cli`, `claude-cli`
- **API key (native protocols):** `ollama-cloud`, `opencode-api`, `grok-bot`, `gemini-api`, `openrouter`

### Optional: BYO remote PostgreSQL

Instead of local PostgreSQL, connect multiple machines to a user-owned remote PostgreSQL instance (Neon, Supabase, Aiven, Railway, or custom):

```bash
ukar-cli db presets
printf '%s\n' "$REMOTE_DSN" | ukar-cli db configure --provider neon --dsn-stdin --direct-dsn-env REMOTE_DIRECT_DSN --max-conns 5
ukar-cli db validate
```

### Start and manage the core service

```bash
# Install and start the native background service (launchd / systemd / Task Scheduler)
node ~/.ukar/install/scripts/install-service.js --install

# Or run in the foreground
bash ~/.ukar/install/scripts/start-ukar.sh
```

Verify core health and version:

```bash
ukar-core --version
curl -fsS http://127.0.0.1:6583/tools/healthcheck
```

Reindex Oracle after every install and upgrade:

```bash
curl -fsS -X POST http://127.0.0.1:6583/tools/oracle.reindex
curl -fsS http://127.0.0.1:6583/tools/oracle.reindex-status
```

### Optional companion tools

- **Tipiti** (zero-extract workspace export/import): `brew install samuraisatoshi/tap/tipiti`
- **tlc-rs** (TLA+ model checking, macOS/Linux): `brew install samuraisatoshi/tap/tlc-rs`
- **Parabok** (hypothesis graph and Pareto frontier): `brew install samuraisatoshi/tap/parabok`

---

## Path 3 — Container (Docker / Podman)

Container mode packages `ukar-core`, PostgreSQL with `pgvector`, and Ollama in one stack.
If you do not want to clone the repo just for compose files, download them from the GitHub release page or repository web UI.

```bash
cp packaging/docker/.env.example packaging/docker/.env
# Edit packaging/docker/.env and set UKAR_API_TOKEN (openssl rand -hex 32)

docker compose -f packaging/docker/docker-compose.yml --env-file packaging/docker/.env up -d
# Or: podman-compose -f packaging/docker/docker-compose.yml --env-file packaging/docker/.env up -d
```

`UKAR_API_TOKEN` is mandatory because the container binds to `0.0.0.0`.
Set the same token in each `ukar-*` MCP client entry on your host.

---

## Path 4 — Build From Source (Contributors Only)

Standard users should **not** build from source.
Use this path only if you are contributing to Ukar or need `CGO_ENABLED=1` tree-sitter AST extraction:

```bash
git clone https://github.com/samuraisatoshi/ukar.git
cd ukar
bash scripts/package.sh --host-only --allow-dirty
```

---

## Troubleshooting

| Symptom | Fix |
|---|---|
| `psql: command not found` | Add PostgreSQL `bin` to `PATH`, for example `/opt/homebrew/opt/postgresql@16/bin` on macOS. |
| `ukar-core: command not found` | Run `brew install samuraisatoshi/tap/ukar` or add `~/.ukar/install/bin` to `PATH`. |
| `ukar-install` warns about missing `config/mcp.json.template` | Upgrade via `brew upgrade samuraisatoshi/tap/ukar` or run `ukar-install` from an extracted release archive. |
| MCP servers missing in your harness | Run `node ~/.ukar/install/scripts/register-all.js --harness all --transport http` and restart the harness. |
| Windows PowerShell script policy error | Run `Set-ExecutionPolicy RemoteSigned -Scope CurrentUser`. |
| Run health diagnostics | `ukar-install --doctor` |
