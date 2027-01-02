# Ukar — Installation

Ukar ships as pre-compiled binaries via **Homebrew** and **GitHub Releases**.
You do **not** need to run `git clone` to install or upgrade Ukar.

## Recommended installation: Homebrew or direct download

### 1. Choose a download channel

#### Channel A — Homebrew (recommended on macOS and Linux)

```sh
brew tap samuraisatoshi/tap
brew trust samuraisatoshi/tap/ukar   # Homebrew 6+ (or: brew trust samuraisatoshi/tap for the whole tap)
brew install samuraisatoshi/tap/ukar
ukar-install
```

Upgrade later with:

```sh
brew upgrade samuraisatoshi/tap/ukar
ukar-install
```

The Homebrew formula installs the full self-contained bundle under `libexec` and links `ukar-core`, `ukar-migrate`, `ukar-install`, and `ukar-cli` into `PATH`.
When you run `ukar-install`, it copies the bundle to `~/.ukar/install`, sets up prerequisites, runs migrations, and registers MCP clients.
It never prompts you to delete the Homebrew Cellar directory.

#### Channel A2 — Conda / Mamba / Micromamba / Pixi (macOS, Linux, Windows)

```sh
conda install -c https://prefix.dev/samuraisatoshi/tap ukar
# Or: mamba / micromamba install -c https://prefix.dev/samuraisatoshi/tap ukar
# Or: pixi global install -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-install
```

*(If published to Anaconda.org, use `-c samuraisatoshi` instead.)*
The Conda package installs the full bundle under `$PREFIX/libexec/ukar` (`%PREFIX%\Library\libexec\ukar` on Windows) and never prompts you to delete the Conda environment.

#### Channel B — Prebuilt GitHub Release archives (macOS, Linux, Windows)

Download the archive for your platform plus `SHA256SUMS` from:
`https://github.com/samuraisatoshi/ukar/releases/latest`

| Machine | File |
|---|---|
| Mac Apple Silicon (M1, M2, M3, M4, M5, ...) | `ukar-<tag>-mac-apple-silicon.tar.gz` |
| Mac Intel | `ukar-<tag>-mac-intel.tar.gz` |
| Linux ARM (Raspberry Pi 4/5 64-bit or ARM server) | `ukar-<tag>-linux-arm64.tar.gz` |
| Linux x86_64 | `ukar-<tag>-linux-x86_64.tar.gz` |
| Windows 10 22H2+ | `ukar-<tag>-windows.zip` (amd64 build) |

Run `uname -m` on macOS or Linux if you are unsure (`arm64` or `x86_64`).

Check integrity before you extract:

```sh
# macOS/Linux
shasum -a 256 -c SHA256SUMS --ignore-missing
```

```powershell
# Windows
Get-FileHash ukar-<tag>-windows.zip -Algorithm SHA256
# Compare the hash with the matching line in SHA256SUMS
```

### 2. Package contents

```text
ukar-<tag>-<label>/   # relocated to ~/.ukar/install/
├── bin/
│   ├── ukar-core[.exe]        # server (HTTP :6583 + MCP endpoints)
│   ├── ukar-migrate[.exe]     # PostgreSQL migration runner
│   ├── ukar-install[.exe]     # TUI installer
│   └── ukar-cli[.exe]         # CLI for AI providers, remote DB, runbooks, and portability
├── mcp/                       # bundles for 7 MCP servers + ukar-core-lean.js
├── config/                    # ukar.yaml, ai-providers.yaml, mcp.json.template
├── scripts/
│   ├── register-all.js        # idempotent 6-harness registrar
│   ├── install-service.js     # launchd / systemd / Task Scheduler service installer
│   ├── start-ukar.{sh,bat}    # starts ukar-core directly
│   ├── install-{macos,linux}.sh / install.ps1
│   ├── hooks/                 # guardrails.js, precompact, and A2A hooks
│   └── lib/                   # ukar-policy.js and shared modules
├── harness/                   # compiled harness reference trees
├── .opencode/plugins/ukar.ts  # OpenCode governance plugin
├── .ukar/commands/global/     # global slash commands
├── docs/oracle-guides/        # tool usage guides
└── README.md
```

### 3. Run the TUI installer

```sh
ukar-install                         # interactive mode (from Homebrew PATH)
./bin/ukar-install                   # interactive mode (from extracted release archive)
ukar-install --yes                   # non-interactive; accepts pre-selected defaults
ukar-install --yes --cli both        # registers Claude Code and OpenCode
ukar-install --yes --cli all         # registers Claude Code, OpenCode, and Cursor
ukar-install --doctor                # checks an existing install without reinstalling
ukar-install --version               # prints version and exits
```

To register all 6 harnesses (`claude`, `codex`, `antigravity`, `opencode`, `cursor`, `grok`) over Streamable HTTP with zero global `UKAR_WORKSPACE_ID` pin:

```sh
node ~/.ukar/install/scripts/register-all.js --harness all --transport http
```

Available `ukar-install` flags:
- `--ukar-dir`: default `~/.ukar/install`. See "Permanent installation directory" below.
- `--workspace-id`: default `"default"`.
- `--cli claude|opencode|cursor|both|all`: default `claude`.
- `--ai-provider`: `auto` (default) or explicit provider name (`ollama`, `magnitude`, `ollama-cloud`, `opencode-api`, `grok-bot`, `gemini-api`, `antigravity`, `grok-build`, `opencode-cli`, `claude-cli`).
- `--db-provider`: `local` (default), `neon`, `supabase`, `aiven`, `railway`, or `custom`.
- `--yes`, `--doctor`, `--version`.

**Cursor:**
The installer writes the 7 MCP servers into `~/.cursor/mcp.json`.
Governance hooks for Cursor remain disabled until Cursor stabilizes hook failure semantics.

Step order (both interactive and `--yes` modes):
1. Relocate the bundle to `~/.ukar/install`.
2. Check prerequisites.
3. Remove any legacy UKAR installation entries.
4. Install missing dependencies (Git, PostgreSQL+pgvector, Node.js, AI provider or Ollama when hardware permits, `jq`, optional `tlc-rs`, background service).
5. Configure `~/.ukar/env`.
6. Register MCP servers and governance hooks for the selected `--cli` targets.
7. Run the final verification check.

> **Harnesses are prerequisites:** Ukar does **not** install AI coding harnesses (`claude`, `opencode`, `agy`, `codex`, `cursor`, `grok`). Install your preferred harness separately before registering MCP servers and hooks.

#### Permanent installation directory

Before registration, `ukar-install` copies the bundle to `~/.ukar/install`.
It skips the copy only when it already runs from `~/.ukar/install`.
Every stored artifact uses the absolute path of `~/.ukar/install`.
Those artifacts include Claude Code hooks, the MCP template, and `UKAR_CORE_REPO`.
Without this copy, running from `~/Downloads/` breaks the installation when you clean `Downloads`.

After a copy from a normal extracted folder, the installer asks to delete the original folder.
It never deletes that folder automatically.
When installed from Homebrew, Linuxbrew, Nix, Scoop, or WinGet, the installer skips the delete prompt.
`--ukar-dir <path>` replaces `~/.ukar/install` with your path.

Upgrades preserve `~/.ukar/env` and `~/.ukar/ai-providers.yaml` untouched.

### Workspace resolution (multiple projects in one installation)

`--workspace-id` writes a boot default for `ukar-core`.
`ukar-core` uses that default only when a request sends no workspace info.
MCP configs omit a global `UKAR_WORKSPACE_ID` on purpose.
Each session resolves its own workspace dynamically from the MCP process `cwd`.
It matches that path against registered workspaces (`workspace_register`).

To pin a workspace manually for one terminal session:

```sh
export UKAR_WORKSPACE_ID=my-workspace
claude
```

### Edit gates: resolution from the edited file

Edit gates block file writes when no card is in `doing`.
They prefer the **edited file** as the workspace signal over the process `cwd`.
Claude Code reads `tool_input.file_path`.
OpenCode reads `args.filePath`.
They fall back to `cwd` or `workspace_roots` only when no file path exists (for example Bash commands).

### OpenCode V2: governance plugin and updates

OpenCode V2 runs one shared background server (`opencode service`).
It loads `.opencode/plugins/ukar.ts` once per open project.
To load updated plugin code after an upgrade, restart the server: `opencode service restart`.
On macOS and Linux, the installer registers `~/.config/opencode/plugins/ukar.ts` pointing to the installed bundle.
On Windows, rerun `ukar-install` after an upgrade so the static plugin copy updates.

### macOS: "Apple could not verify ... is free of malware"

Direct release archive downloads are unsigned and unnotarized today.
Homebrew installs avoid this prompt in most setups.
If Gatekeeper blocks a direct archive download, clear the quarantine attribute inside the extracted folder:

```sh
xattr -r -d com.apple.quarantine .
```

## Prerequisites: manual setup vs. automatic TUI install

| OS | Required package manager | Notes |
|---|---|---|
| macOS | Homebrew | Required for automatic package installation |
| Windows | `winget` or Chocolatey | Tries `winget` first, then `choco` |
| Linux | `apt-get`, `dnf`, or `pacman` | Any one of the three works |

Key optional companion tools:
- **Tipiti** (`brew install samuraisatoshi/tap/tipiti`) — workspace export and zero-extract NFSv3 import.
- **tlc-rs** (`brew install samuraisatoshi/tap/tlc-rs`) — TLA+ model checker without Java (macOS and Linux).
- **Parabok** (`brew install samuraisatoshi/tap/parabok`) — hypothesis graph and Pareto frontier engine.

## Manual steps after the TUI finishes

1. Sign in to your AI CLI (`claude`, `opencode auth login`, `grok`, or `agy`).
2. Configure heterogeneous AI provider routing if you skipped local Ollama (`ukar-cli ai providers`, `ukar-cli ai configure`, `ukar-cli ai validate`).
3. Start `ukar-core` if you deselected the background service (`node ~/.ukar/install/scripts/install-service.js --install` or `bash ~/.ukar/install/scripts/start-ukar.sh`).
4. Reindex Oracle (`curl -fsS -X POST http://127.0.0.1:6583/tools/oracle.reindex`).
5. Restart your AI harnesses to load the updated MCP servers and hooks.
6. Configure Git `user.name` and `user.email` if the final check warns about them.

## Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| `ukar-core: command not found` | Binary is not in `PATH` | Run `brew install samuraisatoshi/tap/ukar` or add `~/.ukar/install/bin` to `PATH` |
| `fatal: credential store unavailable` | `libsecret` is missing (Linux) | Run `sudo apt install libsecret-1-0` or set `UKAR_CREDENTIAL_BACKEND=env` |
| `Connection refused` during setup | PostgreSQL is not running | Start PostgreSQL (`brew services start postgresql@16` on macOS) or configure a BYO remote DB with `ukar-cli db configure` |
| Service does not start at login (Linux) | `loginctl` linger is off | Run `loginctl enable-linger $USER` |
| `Dirty database version N` on boot | Earlier migration stopped midway | `ukar-core` repairs this state automatically on next boot; inspect logs if boot still fails |

## Reply language

Agents write all repository text in ASD-STE100 English by default.
To change reply language, set `language` in `~/.claude/settings.json` or add a line to `AGENTS.md`.
