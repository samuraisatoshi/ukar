# Ukar — Installation

## Recommended installation: direct download and TUI

### 1. Download and verify

Only one download channel exists: **GCP Artifact Registry**.

- **GCP Artifact Registry (official and only active channel)** —
  generic repository `ukar-releases`, project `legacy-sandbox-project`, region
  `us-central1`, package `ukar`. The Azure DevOps pipeline (`azure-pipelines.yml`
  at the repository root) runs on each `v*` tag pushed to `main`.
  It rebuilds the package on its own agent.
  It publishes the package with the tag as the version.
  IAM limits read access to your corporate Google account (`example.com` or
  `example-org.com`). You need no PAT or extra setup:
  ```sh
  gcloud auth login   # Run once with your @example.com or @example-org.com account
  # List published versions from newest to oldest:
  gcloud artifacts versions list \
    --project=legacy-sandbox-project --location=us-central1 --repository=ukar-releases \
    --package=ukar --sort-by=~createTime --limit=5
  # Replace <version> with the newest version from the list (for example v0.6.2).
  # The generic format does not accept an alias such as "latest". Use the exact version.
  gcloud artifacts generic download \
    --project=legacy-sandbox-project --location=us-central1 --repository=ukar-releases \
    --package=ukar --version=<version> --destination=. \
    --name=ukar-<version>-<label>.tar.gz   # or .zip on Windows
  gcloud artifacts generic download \
    --project=legacy-sandbox-project --location=us-central1 --repository=ukar-releases \
    --package=ukar --version=<version> --destination=. --name=SHA256SUMS
  ```
- **The git `releases/` folder is obsolete. Do not use it.**
  `main` stores v0.4.1 and `dev` stores 0.2.4. No new release enters that folder.

> **Do not use v0.5.6.** That release omits `scripts/lib/ukar-tool-ref.js`.
> The governance hook imports that file. On an installed package, the OpenCode
> plugin disables governance. The Claude Code hook fails to import.
> v0.5.7 fixes this defect. Since v0.5.7, `package.sh` fails the build when a
> shipped script imports an omitted file. Use v0.5.8 or later.
> Older versions remain in the registry, but do not install them.

> **Use v0.6.2. Do not install v0.6.0 or v0.6.1.**
>
> - **v0.6.1: security.** The v0.6.0 binaries contain known vulnerabilities in
>   the Go standard library, `golang.org/x/net`, and OpenTelemetry. v0.6.1 builds
>   with Go 1.27.5, `x/net` v0.64.0, and `otel` v1.47.0. The release pipeline now
>   runs `govulncheck` on each packaged binary. It stops on any finding.
> - **v0.6.2: no write to an unselected workspace.** `ukar-core` rejects a tool
>   call that names no registered workspace (HTTP 400). Previously, those calls
>   went to the `"default"` workspace. A session takes its workspace from
>   `UKAR_WORKSPACE_ID`, or else from the folder where you start it.
> - **After installation, run `ukar-install --doctor` once.** It finds an old
>   `UKAR_WORKSPACE_ID` line in `~/.ukar/env`. It removes that line when you answer
>   yes, so no global workspace stays active.
> - **A script or `curl` call to `ukar-core` must send a workspace.** Send the
>   `X-Ukar-Workspace` header, or `workspace_id` in the body. In the web console,
>   select a workspace in the switcher.
>
> **Changes in v0.6.0**
>
> - **Windows: A2A works between terminal sessions.** The A2A hooks no longer
>   need a POSIX shell. They run `curl` with an argument list and pass the body
>   on stdin. `cmd.exe` quoting cannot break them. No hook needs `pgrep`,
>   `pkill`, `ps`, or `bash` on Windows.
> - **TLA+: `tlc-rs` 0.3.0 or later.** `ukar-core` rejects an older `tlc-rs` and
>   prints the fix: `brew upgrade tlc-rs`. Install with
>   `brew install samuraisatoshi/tap/tlc-rs`. No Java runtime is necessary.
>   `tlc-rs` has no Windows build. On Windows, model checking stays off unless
>   `UKAR_TLC_RS_BIN` names a binary.
> - **Parabok is the official external hypothesis-exploration plugin (`>= 1.1.0`).**
>   ACVC was discontinued and the legacy `acvc_*` tools of `ukar-code` were removed in `v0.6.0`.
>   Install [samuraisatoshi/parabok](https://github.com/samuraisatoshi/parabok)
>   (`brew install samuraisatoshi/tap/parabok` on macOS/Linux,
>   `scoop install samuraisatoshi/parabok` on Windows) and register it alongside
>   Ukar with `node scripts/register-all.js --with-parabok` (stdio `parabok mcp`,
>   or `--with-parabok=http` for a `parabok mcp --http 127.0.0.1:6589` sidecar).
>   `ukar-core` detects it automatically in `GET /tools/healthcheck` under `plugins.parabok`.
> - **Local use only.** Each developer runs `ukar-core` on their own machine
>   (`127.0.0.1`). This release does not support remote deployment.

> **Select the file by your machine name:**
>
> | Machine | File |
> |---|---|
> | Mac Apple Silicon (M1, M2, M3, M4, M5, ...) | `ukar-<version>-mac-apple-silicon.tar.gz` |
> | Mac Intel | `ukar-<version>-mac-intel.tar.gz` |
> | Linux ARM (for example Raspberry Pi or ARM server) | `ukar-<version>-linux-arm64.tar.gz` |
> | Linux x86_64 (most PCs and servers) | `ukar-<version>-linux-x86_64.tar.gz` |
> | Windows | `ukar-<version>-windows.zip` (amd64 build only) |
>
> Run `uname -m` on macOS or Linux if you are unsure.
> `arm64` selects `mac-apple-silicon` or `linux-arm64`.
> `x86_64` selects `mac-intel` or `linux-x86_64`.

Full file names: `ukar-<version>-{mac-intel,mac-apple-silicon,linux-x86_64,linux-arm64}.tar.gz`
or `ukar-<version>-windows.zip`. Check integrity before you extract:

```sh
# macOS/Linux
shasum -a 256 -c SHA256SUMS --ignore-missing
```
```powershell
# Windows
Get-FileHash ukar-<version>-windows.zip -Algorithm SHA256
# Compare the hash manually with the matching line in SHA256SUMS
```

### 2. Extract — package contents

```
ukar-<version>-<label>/   # label: mac-intel, mac-apple-silicon, linux-x86_64, linux-arm64, windows
├── bin/
│   ├── ukar-core[.exe]        # server (HTTP :8080 + MCP tools)
│   ├── ukar-migrate[.exe]     # Postgres migration runner
│   └── ukar-install[.exe]     # TUI installer; run this binary
├── mcp/                      # bundles for 7 MCP servers (ukar-code/infra/data/kanban/workspace/system/security)
├── config/                   # ukar.yaml + mcp.json.template
├── scripts/
│   ├── install-{macos,linux}.sh / install.ps1   # alternative without TUI
│   ├── start-ukar.{sh,bat}    # starts ukar-core after installation
│   ├── hooks/                # guardrails.js + A2A hooks
│   └── lib/                  # ukar-policy.js and guardrails.js dependencies
├── .opencode/plugins/ukar.ts  # OpenCode governance plugin
├── docs/oracle-guides/       # tool usage guides (see the Oracle page)
├── internal/infra/tlcrs/      # tlc-rs adapter (TLA+ without Java; binary via Homebrew)
└── README.md
```

### 3. Run the TUI installer

```sh
./bin/ukar-install                         # interactive mode (bubbletea)
./bin/ukar-install --yes                   # non-interactive; accepts pre-selected defaults
./bin/ukar-install --yes --cli both        # registers Claude Code and OpenCode
./bin/ukar-install --yes --cli all         # registers Claude Code, OpenCode, and Cursor
./bin/ukar-install --doctor                # checks an existing install without reinstalling (see /Doctor)
./bin/ukar-install --version               # prints version and exits
```

Available flags:
- `--ukar-dir`: default `~/.ukar/install`. See "Permanent installation directory" below.
- `--workspace-id`: default `"default"`.
- `--cli claude|opencode|cursor|both|all`: default `claude`.
  `both` registers Claude Code and OpenCode only. `all` also includes Cursor.
- `--yes`, `--doctor`, `--version`.

**Cursor (`CD-INSTALLER-CURSOR-GOVERNANCE-PARITY`):**
The installer registers the 7 MCP servers in `~/.cursor/mcp.json`.
That global Cursor config uses the same `{command,args,env}` format as `~/.claude.json`.
The installer does not register governance hooks for Cursor yet.
Cursor hooks (`beforeShellExecution` and `beforeMCPExecution`) have documented reliability bugs.
A malformed JSON response allows the command instead of blocking it.
Only the first hook in a trigger array runs.
Therefore, Cursor hooks do not equal Claude Code hooks yet.
Workspace resolution by process `cwd` also remains unconfirmed for multiple Cursor windows.
Check in Cursor that the servers appear and resolve the correct workspace.

**Interactive mode** lists missing dependencies pre-selected. You can toggle items before confirmation.
**`--yes`** skips the UI and installs missing dependencies.
Only JRE never auto-selects when missing.
The background service auto-selects like any other missing dependency.
`--yes` continues after a step fails and reports the total failure count at the end.

Step order (both modes):
1. Move the installation to the permanent directory (see below).
2. Check prerequisites.
3. Remove any legacy UKAR installation.
4. Install missing dependencies in order:
   Git → Postgres+pgvector → Node → Claude CLI → opencode CLI → Ollama → models → jq → (JRE) → (service).
5. Configure `~/.ukar/env`.
6. Register MCP servers and governance hooks for the selected `--cli` targets.
7. Run the final check.

#### Permanent installation directory (`CD-INSTALLER-RELOCATE-CANONICAL-DIR`)

Before registration, `ukar-install` copies itself to `~/.ukar/install`.
That copy includes binaries, `config/`, `scripts/`, and `mcp/`.
It skips the copy only when it already runs from `~/.ukar/install`.
Every stored artifact uses the absolute path of the installer directory.
Those artifacts include Claude Code hooks, the MCP template, and `UKAR_CORE_REPO`.
Without this copy, running from `~/Downloads/ukar-vX.Y.Z-.../` makes `Downloads` the permanent root.
Cleaning `Downloads` then breaks the installation.

After a successful copy, the installer asks to delete the original folder.
It never deletes that folder automatically, even with `--yes`.
The folder stays on disk until you remove it manually or accept the prompt in interactive mode.
`--ukar-dir <path>` replaces `~/.ukar/install` with your path. Relocation still runs to that path.

**Upgrades work the same way.**
Download the new version and extract it anywhere, including `Downloads`.
Run `ukar-install` from the extracted folder.
The installer updates binaries, scripts, and config inside `~/.ukar/install`.
It never modifies `~/.ukar/env`.

### Workspace resolution (multiple projects in one installation)

`--workspace-id` writes a boot default for `ukar-core`.
`ukar-core` uses that default only when a request sends no workspace info.
It does not pin the workspace of each Claude Code or OpenCode session.
The MCP configs (`~/.claude.json`, `~/.config/opencode/opencode.json`, `~/.cursor/mcp.json`) omit a workspace ID on purpose.
Each session resolves its own workspace dynamically from the MCP process `cwd`.
It matches that path against registered workspaces (`workspace_register`).

**Cursor:** This `cwd` design assumes one MCP process per terminal session (Claude Code CLI or opencode CLI).
`~/.cursor/mcp.json` is a global Cursor config.
If Cursor spawns one process per window, behavior matches the CLI tools.
If Cursor reuses one process for all windows, all windows share the first workspace.
This project has not confirmed Cursor multi-window behavior yet.
Set `UKAR_WORKSPACE_ID` manually if a Cursor window uses the wrong workspace.

To pin a workspace manually, export `UKAR_WORKSPACE_ID` before you start the CLI:

```sh
export UKAR_WORKSPACE_ID=my-workspace
claude
```

This variable only works when you set it in the launch shell.
Setting it inside an active session does not affect the running MCP server.
Close the session completely and open a new one after you export the variable.

### Edit gates: resolution from the edited file

Edit gates block file writes when no card is in `doing`.
They prefer the **edited file** as the workspace signal over the process `cwd`.
Claude Code reads `tool_input.file_path`. OpenCode reads `args.filePath`.
A hook subprocess does not always inherit the project `cwd`.
OpenCode confirmed this issue on 2026-10-25 (see `CD-GATE-HOOK-FILEPATH-RESOLUTION` and `CD-OPENCODE-PLUGIN-GATE-WS-RESOLUTION`).
Previously, the hook resolved the wrong or empty workspace and blocked valid edits.
Both `scripts/hooks/kanban-gate-check.js` (Claude Code) and `.opencode/plugins/ukar.ts` (OpenCode) now check the target file first.
They fall back to `cwd` or `workspace_roots` only when no `file_path` exists (for example Bash commands).

### OpenCode V2: governance plugin and updates

OpenCode V2 runs one **shared background server** (`opencode service`).
It loads `.opencode/plugins/ukar.ts` **once per open project**.
The log `~/.local/share/opencode/log/opencode.log` records `loading plugin` or `failed to load plugin`.
On load failure, the UI shows `Server plugin error`.
V2 requires `export default` to be an object `{ id, setup }`.
V2 rejects the old factory-function format and loads zero hooks.
This repository plugin uses the V2 format. Ukar supports OpenCode V2 only.

Unlike the Claude Code `PreToolUse` hook, which spawns a new process per call, OpenCode keeps the plugin in memory.
Checks on OpenCode 2.3.0 with a symlinked plugin confirm these facts:

- **Editing the plugin file does not reload the running server.**
- **`POST /api/location/reload` runs `setup` again, but reuses the cached module.**
  Use it for config reloads, not for new plugin code.
- **To load new plugin code, restart the server:** `opencode service restart`.
  That command closes open chats. Run it after initial install and after each Ukar update.

**Plugin update propagation differs by OS:**
On macOS and Linux, the installer symlinks `.opencode/plugins/ukar.ts` to `~/.config/opencode/plugins/ukar.ts`.
A `git pull` updates the global plugin automatically. Restart the OpenCode server to load the change.
On **Windows**, the installer writes a static **copy** (symlinks require developer mode or admin rights).
After a `git pull` or upgrade on Windows, run the installer again (or the OpenCode registration step).
Restarting the server alone does not update the plugin copy on Windows.

**Each conversation has its own A2A identity.**
One server handles all chats across all projects.
The plugin announces each conversation on the roster when it first sees it.
The session ID is `opencode-` plus the conversation ID, with its project directory.
Its inbox file lives at `~/.config/ukar/inbox-opencode-<id>.jsonl`.
The MCP proxy links each call to its conversation using the `ai.opencode/sessionID` metadata.
OpenCode 2.3.0 sends that metadata on every call.
Older OpenCode versions that omit it send unattributed calls. Update OpenCode if you use an older version.
After an Ukar upgrade, restart the OpenCode server as shown above.

**A2A messages enter the conversation context directly.**
When another session calls `agent.send` to `opencode-<id>`, the plugin shows the current ID in each request identity block.
The plugin delivers the text on the next request of that conversation.
It marks the text as data from another session, never as an instruction.
An action request needs your confirmation.
The plugin asks the model to report the message in its reply.
The message stays in context for the entire turn (full text first, then a summary).
It stays through tool chains until you send the next message and history shows a reply.

The file `inbox-opencode-<id>.jsonl` is the permanent record. The unread queue stays in memory.
An idle conversation receives messages when it runs again.
Known limits:
- If `ukar-core` takes longer than 2 s to reply, the request proceeds without waiting.
  Messages already marked read in that window do not appear in that conversation.
- Restarting the OpenCode server drops queued messages not yet shown. The inbox file keeps every message.
- A conversation resumed after an upgrade can show an old ID in history (`opencode-<number>`).
  The identity block marks the current ID as the only valid ID.

**Verify delivery with the delivery log.**
The plugin writes one JSON line per event to `~/.config/ukar/a2a-delivery.log`.
It never writes message text.
Event types:
- `drain`: the plugin read the message from `ukar-core`.
- `block`: the plugin added the block to a request context, with the turn request number.
- `turn-end`: the turn ended. `outcome: delivered` means the model received the block in an answered request.
  `reply_names_sender` shows whether any reply in that turn named the sender or A2A.
- `drain-failed`: includes the failure reason.
- `plugin-loaded`: written when each project runs its first request on new code after `opencode service restart`.

`delivered` does not prove the model acted on the message.
A reply that ignores the message records `reply_names_sender: false`.
If chats run after a restart and no new `plugin-loaded` line appears, the service still runs old code.
When the log exceeds 1 MiB, it rotates to `a2a-delivery.log.1` and opens a new file.

**Known limitation (v0.5.9 to v0.6.2): long OpenCode conversations.**
In two real conversations with hundreds of thousands of context tokens, the log showed `block` and `turn-end` with `outcome: delivered`.
However, the model replies did not mention the message (`reply_names_sender: false`).
In isolated test chats with the same plugin and model, the first sentence reports the message.
Investigation continues. Until a fix lands, do not rely only on the model reply.
Check `~/.config/ukar/inbox-opencode-<id>.jsonl` directly, or ask the model to read it.

### macOS: "Apple could not verify ... is free of malware"

On first run of `./bin/ukar-install`, `ukar-core`, or `ukar-migrate`, macOS Gatekeeper can show:

> "ukar-install" Not Opened — Apple could not verify "ukar-install" is free of
> malware that may harm your Mac or compromise your privacy.

**Root cause:** Apple does not sign or notarize these binaries.
[Distribution](/Distribution) ("Residual manual steps") documents this gap.
Nobody configured `APPLE_CERT_B64` or `APPLE_CERT_PASSWORD`, and the pipelines that used them are inactive (`CD-976/977`).
This is an infrastructure gap, similar to the npm billing block. It is not a code bug.
`xattr` removes the warning only; it does not fix the root cause.

**Workaround** inside the extracted folder:

```sh
xattr -r -d com.apple.quarantine .
```

The `-r` flag (recursive) is necessary.
The TUI runs `ukar-core` and `ukar-migrate` during installation.
All three binaries must clear the quarantine attribute.

## Prerequisites: manual setup vs. automatic TUI install

**The only required prerequisite is a system package manager.**
The TUI detects and installs Git, Node, Postgres+pgvector, Ollama, CLIs, and `jq` using that manager.

| OS | Required package manager | Notes |
|---|---|---|
| macOS | **Homebrew** (must already exist; no fallback) | If `brew` is missing, automatic install fails |
| Windows | **winget** (built into Windows 10 1709+/11) or **Chocolatey** | Tries `winget` first, then `choco` |
| Linux | **apt-get**, **dnf**, or **pacman** | Any one of the three works |

**Dependencies and automatic install support** (source: `internal/installer/deps.go`):

| Dependency | Required? | Auto-install via package manager? |
|---|---|---|
| Git | Yes | Yes — all OSes |
| Node.js LTS | Yes | Yes — all OSes |
| Postgres 16 + pgvector | Yes | Yes, including the pgvector extension and role/db creation. On Windows, the installer downloads a pinned zip from GitHub and extracts it into Postgres |
| Claude Code CLI / opencode CLI | Yes, if `--cli` includes it | Yes, via `npm install -g` (not an OS package) |
| Cursor IDE | No | The installer only writes `~/.cursor/mcp.json` when `--cli` includes `cursor` or `all`. Install Cursor manually from https://cursor.com |
| Ollama | Yes | **macOS and Windows only** (`brew`/`winget`/`choco`). **Linux gap:** no `apt`/`dnf`/`pacman` mapping exists. Install Ollama manually on Linux with `curl -fsSL https://ollama.com/install.sh \| sh` before running the TUI |
| Ollama models (`embeddinggemma`, `llama3.2`, `gpt-oss`) | Yes | Yes, via `ollama pull`, once Ollama runs |
| `jq` | Yes, except Windows | Yes. Windows skips `jq` because the statusline script uses bash |
| `tlc-rs` 0.3.0 or later | **Optional** | Never auto-selected. Select it manually in interactive mode. Available via Homebrew only (`brew install samuraisatoshi/tap/tlc-rs`, macOS and Linux). No Windows build exists. Needed only for the TLA+ model checker. `ukar-core` rejects older versions (`brew upgrade tlc-rs`) |
| Background service (launchd/systemd/Task Scheduler) | **Optional**, selected by default | Auto-selected like other missing dependencies. Registers `ukar-core` to start at boot/login. Deselect manually in interactive mode for CI or sandboxes. `--yes` always installs it |

## Manual steps after the TUI finishes

The installer never performs these steps. It lists them as next steps:

1. **Sign in to Claude Code** (`claude` → interactive OAuth) and/or **OpenCode** (`opencode auth login`).
2. **Start `ukar-core` if you deselected the background service.**
   By default, the TUI registers and starts `ukar-core` via launchd, systemd, or Task Scheduler.
   If you skipped that step, run `scripts/start-ukar.sh` (or `.bat` on Windows).
3. **Restart Claude Code, OpenCode, or Cursor** to load the new MCP servers and hooks.
4. **Configure Git `user.name` and `user.email`** if the final check warns about them.
   Missing Git identity does not block install, but commits require it.
5. **Start the Ollama app or service manually** if the API does not respond within ~10 seconds.
6. **Verify Cursor MCP settings.** Confirm all 7 servers appear and at least one tool responds.
   Cursor limits active tools per request (reported ~40, possibly ~80 with dynamic context discovery).
   The 7 Ukar servers expose more tools than that limit. Disable unused tools in Cursor if needed.

Zero-touch alternative from a repository checkout (not the zip archive):
Run `scripts/install-{macos,linux}.sh --yes` or `install.ps1` with `UKAR_ASSUME_YES=1`.
Those scripts register MCP servers for Claude Code **and** OpenCode by default.
Use `--cli claude|opencode|cursor|both|all`. `both` selects Claude and OpenCode only.
`all` and `cursor` include Cursor. Each session binds its workspace from `cwd`.

---

## Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| `ukar-core: command not found` | Binary is not in `PATH` | Use `~/.ukar/install/bin/ukar-core` or add `~/.ukar/install/bin` to `PATH` |
| `fatal: credential store unavailable` | `libsecret` is missing (Linux) | Run `sudo apt install libsecret-1-0` or set `UKAR_CREDENTIAL_BACKEND=env` |
| `Connection refused` during setup | Postgres is not running | Start Postgres: `brew services start postgresql@16` (macOS) |
| Service does not start at login (Linux) | `loginctl` linger is off | Run `loginctl enable-linger $USER` |
| `Dirty database version N. Fix and force version.` on boot | An earlier migration stopped midway (Ctrl-C, power loss, OOM) and left `schema_migrations` dirty | Since `CD-INSTALLER-MIGRATION-DIRTY-SELFHEAL`, `ukar-core` detects and repairs this state on the next boot (`dirty-state self-heal succeeded`). If boot still fails, report the full log before you edit `schema_migrations` manually |

## Reply language

Agents write all text in ASD-STE100 English by default.
The rule is the Writing rule section of the resource `ukar://agents`.
To change the reply language, set `language` in `~/.claude/settings.json` (Claude Code) or add a line to your `AGENTS.md` (OpenCode).
A language other than English changes the reply language only. The sentence limits still apply.
