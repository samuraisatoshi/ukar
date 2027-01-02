# Harness Setup — Global vs. Project MCP & Workspace Isolation

This guide shows how to connect **Ukar** to every supported AI coding harness, when to configure MCP **globally** versus **per project**, and how to prevent cross-workspace leaks.

> **Prerequisite:** Install your chosen AI coding harness (`claude`, `opencode`, `agy`, `codex`, `cursor`, or `grok`) yourself first. Ukar never installs harnesses — it only registers MCP servers, hooks, and skills into harnesses you already have.

---

## Automatic Setup (Recommended)

Use the idempotent registrar shipped with your Ukar installation. It never writes `UKAR_WORKSPACE_ID` globally, so one machine can safely serve many projects.

```bash
# Connect all 6 harnesses over Streamable HTTP (default recommended transport)
node ~/.ukar/install/scripts/register-all.js --harness all --transport http

# Or connect one harness at a time
node ~/.ukar/install/scripts/register-all.js --harness claude --transport http
node ~/.ukar/install/scripts/register-all.js --harness opencode --transport http
node ~/.ukar/install/scripts/register-all.js --harness antigravity --transport http
node ~/.ukar/install/scripts/register-all.js --harness codex --transport http
node ~/.ukar/install/scripts/register-all.js --harness cursor --transport http
node ~/.ukar/install/scripts/register-all.js --harness grok --transport http
```

### Useful Flags

| Flag | Values | Purpose |
| --- | --- | --- |
| `--harness` | `all`, `claude`, `opencode`, `antigravity`, `codex`, `cursor`, `grok` | Target harness(es) to update without touching unrelated MCP servers |
| `--transport` | `http` (recommended), `stdio` (fallback) | Streamable HTTP directly to `ukar-core` (`/mcp/{profile}`) or Node stdio wrappers |
| `--profile` | `split` (default), `core` | 7 focused servers vs. single lean server (`ukar-core-lean`) |
| `--local-provider` | `none`, `ollama`, `magnitude` | Optional zero-key local routing for Claude Code and OpenCode |
| `--dry-run` | flag | Preview changes before writing config files |

---

## Choosing a Profile (`split` vs. `core`)

| Profile | Registered Servers | Best For |
| --- | --- | --- |
| `split` (default) | `ukar-code`, `ukar-data`, `ukar-infra`, `ukar-kanban`, `ukar-workspace`, `ukar-system`, `ukar-security` | Full governance, Kanban, Vault, infra, and code intelligence |
| `core` | `ukar-core-lean` | Tight context budgets or quick exploratory sessions |

All profiles talk to the same `ukar-core` instance (`http://127.0.0.1:6583` by default) and hold zero secrets.

---

## Setup by Harness

### 1. Claude Code

- **Global config:** `~/.claude.json` (`mcpServers`)
- **Project config:** `<repo>/.mcp.json`
- **Skill path:** `~/.claude/skills/ukar-frontdoor/SKILL.md`
- **Guardrails:** `PreToolUse` hook via `~/.claude/settings.json` (`scripts/hooks/guardrails.js`)
- **Local zero-key option:** `--local-provider ollama` or `--local-provider magnitude` writes `~/.claude/ukar-local-profile.json` and merges env settings into `~/.claude/settings.json`.

```json
{
  "mcpServers": {
    "ukar-code": { "type": "http", "url": "http://127.0.0.1:6583/mcp/code" },
    "ukar-kanban": { "type": "http", "url": "http://127.0.0.1:6583/mcp/kanban" },
    "ukar-data": { "type": "http", "url": "http://127.0.0.1:6583/mcp/data" }
  }
}
```

### 2. OpenCode

- **Global config:** `~/.config/opencode/opencode.json` (`mcp`)
- **Project config:** `<repo>/opencode.json`
- **Plugin:** `<repo>/.opencode/plugins/ukar.ts` (governance parity with Claude Code hook)
- **Skill path:** `~/.config/opencode/skills/ukar-frontdoor/SKILL.md`
- **Format quirk:** OpenCode uses `"type": "remote"` for Streamable HTTP and `"type": "local"` with `"command": [...]` for stdio.

```json
{
  "mcp": {
    "ukar-code": { "type": "remote", "url": "http://127.0.0.1:6583/mcp/code", "enabled": true },
    "ukar-kanban": { "type": "remote", "url": "http://127.0.0.1:6583/mcp/kanban", "enabled": true }
  }
}
```

### 3. Antigravity (`agy`)

- **Global config:** `~/.gemini/config/mcp_config.json` (`mcpServers`)
- **Skill path:** `~/.gemini/antigravity/skills/ukar-frontdoor/SKILL.md`
- **Format quirk:** Antigravity HTTP entries use `serverUrl` (not `url`) and include `?tool_style=underscore` for Ukar servers.

```json
{
  "mcpServers": {
    "ukar-code": { "serverUrl": "http://127.0.0.1:6583/mcp/code?tool_style=underscore" },
    "ukar-kanban": { "serverUrl": "http://127.0.0.1:6583/mcp/kanban?tool_style=underscore" }
  }
}
```

### 4. Codex CLI

- **Global config:** `~/.codex/config.toml` (managed block between `# BEGIN UKAR-MCP MANAGED` and `# END UKAR-MCP MANAGED`)
- **Skill path:** `~/.codex/skills/ukar-frontdoor/SKILL.md`
- **Format quirk:** Uses TOML tables (`[mcp_servers."ukar-code"]` and optional `[mcp_servers."ukar-code".http_headers]`).

```toml
# BEGIN UKAR-MCP MANAGED
[mcp_servers."ukar-code"]
url = "http://127.0.0.1:6583/mcp/code"

[mcp_servers."ukar-kanban"]
url = "http://127.0.0.1:6583/mcp/kanban"
# END UKAR-MCP MANAGED
```

### 5. Cursor

- **Global config:** `~/.cursor/mcp.json` (`mcpServers`)
- **Project config:** `<repo>/.cursor/mcp.json`
- **Skill path:** `~/.cursor/skills/ukar-frontdoor/SKILL.md`
- **Format:** Standard `mcpServers` JSON with `"type": "http"` and `"url"`.

### 6. Grok Build / Grok CLI

- **Global config:** `~/.grok/mcp.json` (`mcpServers`)
- **Skill path:** `~/.grok/skills/ukar-frontdoor/SKILL.md`
- **Extras:** `register-all.js` also installs the Grok persona and pre-tool hook alongside `~/.grok/mcp.json`.
- **Format:** Standard `mcpServers` JSON with `"type": "http"` and `"url"`.

Restart your harness after updating its MCP configuration so it reloads the server list.

---

## Global vs. Per-Project MCP Configuration

| Dimension | Global Configuration (Default) | Per-Project Configuration |
| --- | --- | --- |
| **Where** | `~/.claude.json`, `~/.config/opencode/opencode.json`, etc. | `.mcp.json`, `opencode.json`, `.cursor/mcp.json` inside the repo |
| **Setup effort** | Once per machine | Per repository |
| **Multi-repo switching** | Seamless — `cwd` resolves the workspace automatically | Each repo pins only the servers it wants |
| **Schema token cost** | Higher if you register all 7 profiles everywhere | Lower — enable only needed profiles (e.g. `code` + `kanban` + `data`) |
| **Team sharing** | Personal to your machine | Committable **only if it contains zero secrets or personal paths** |
| **Best choice for** | Solo developers and multi-project machines | Repos needing strict profile trimming or custom `orchestrator`/`component` docs |

**Recommended hybrid setup:**
Register globally with `--transport http` (and no `UKAR_WORKSPACE_ID`), then add a lightweight project config only in repositories where you want to restrict MCP profiles to reduce turn-0 schema tokens.

---

## Preventing Cross-Workspace Leaks (Critical Rules)

One `ukar-core` daemon serves all your registered workspaces. Follow these rules so sessions never read or mutate the wrong project:

1. **NEVER set `UKAR_WORKSPACE_ID` globally.**
   Do not put `UKAR_WORKSPACE_ID` in `~/.claude.json`, `opencode.json`, `config.toml`, `~/.zshrc`, `~/.bashrc`, or Windows user environment variables. A global pin binds every chat on the machine to one workspace and breaks isolation.
2. **Rely on directory (`cwd`) resolution.**
   Start your harness inside the registered project folder. Ukar resolves the workspace from the folder path via `workspace.resolve-path`.
3. **Override only per shell session, before startup.**
   If you must override the workspace once, export it in the terminal **before** launching the harness:
   ```bash
   export UKAR_WORKSPACE_ID=my-project
   claude
   ```
   Setting `UKAR_WORKSPACE_ID` inside an already-running chat has no effect.
4. **One fresh chat per project folder.**
   Do not start a chat in Repo A and ask it to edit Repo B. Cross-workspace reads are allowed for context; cross-workspace writes are rejected with HTTP `403` unless an explicit `workspace_link` or `parentWorkspaceId` connects an `orchestrator` to a `component`.
5. **Use A2A messaging for cross-workspace changes.**
   To ask another workspace to perform a change, send a request via A2A to the session that owns that workspace instead of bypassing isolation.
6. **Never commit secrets into project MCP files.**
   If you use a remote `ukar-core` with bearer tokens, keep `Authorization` headers only in user-level config or environment variables, never in Git.

---

## Related Guides

- [../SETUP-GUIDE.md](../SETUP-GUIDE.md) — OS setup, PostgreSQL, AI providers, and troubleshooting fixes
- [Multi-MCP.md](Multi-MCP.md) — Complete profile breakdown and server topology
- [Workspaces.md](Workspaces.md) — `standalone`, `orchestrator`, and `component` workspace binding
- [Remote-Tailscale-MCP.md](Remote-Tailscale-MCP.md) — Connecting remote agents securely over Tailscale HTTPS
- [opencode-adapter.md](opencode-adapter.md) — OpenCode plugin details
