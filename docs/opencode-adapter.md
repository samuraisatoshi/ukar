# OpenCode adapter for Ukar

OpenCode reads `AGENTS.md` at each start.
That file stays short.
This document holds the setup details that `AGENTS.md` leaves out.
The rules are in `docs/agent-rules/` and in `ukar://agents`.

## Load order

- Read `ukar://agents` with ReadMcpResourceTool for full governance. It uses no context until you read it.
- Use `.opencode/skills/*` and `.opencode/commands/*` for operational flows. Those host-neutral files are symlinks to `.ukar/skills` and `.ukar/commands`.
- Read MCP resources on demand: `ukar://agents`, `ukar://reasoning`, `ukar://design-invariants`, and `ukar://output-policy`.
- For an unknown tool or workflow, run `rag_oracle-search query="<intent>" domain="tools|workflows|governance"`.

## OpenCode runtime

- MCP config: `~/.config/opencode/opencode.json` or the project `opencode.json`, under `mcp`.
- Register the Ukar MCP servers with `node scripts/register-opencode.js --workspace` or `--global`.
- Governance plugin: `.opencode/plugins/ukar.ts`. It contains the policy engine, the kanban gate, and the A2A roster. It matches Claude Code at phase 2 parity.
- Refresh command and skill links with `node scripts/sync-ukar-assets.js --client=opencode`.
- Restart the active OpenCode session after you change MCP bundles or config.

## Tool names by host

- Claude Code uses `mcp__<server>__<tool>`. Example: `mcp__ukar-kanban__cardtask_decompose`.
- OpenCode V2 uses `<server>_<tool>`. Example: `ukar-kanban_cardtask_decompose`.
- A server name contains only letters, digits, and hyphens.
- The first `_` in OpenCode ends the server name.
- The first `__` after `mcp__` in Claude Code ends the server name.
- Docs use the Claude Code spelling. Gate messages and cardtask contracts (`allowed_tools_by_host`) show both spellings.
- A name that matches neither spelling is an error. Do not guess.
- Rule: Oracle guide `tool-names-by-host`.

## Dual-client setup

Use these commands to set up both Claude Code and OpenCode on one machine:

```bash
# Register both CLIs (default; run after npm install @ukar/ukar)
node packaging/npm/packages/@ukar/ukar/postinstall.js --client=both

# Register only OpenCode (does not change ~/.claude/settings.json)
node packaging/npm/packages/@ukar/ukar/postinstall.js --client=opencode

# Register only Claude Code
node packaging/npm/packages/@ukar/ukar/postinstall.js --client=claude-code
```

Both CLIs connect to the same `ukar-core` at `127.0.0.1:6583`.

## Troubleshooting

- `ukar-core` offline: MCP tools return network errors. Start `ukar-core` with `./dev/run.sh` or launchd.
- Wrong workspace: Check the `UKAR_WORKSPACE_ID` variable or `cwd` resolution.
- A2A messages for OpenCode sessions: Check `~/.config/ukar/inbox-{pid}.jsonl`.
- Stale session in the roster: Sessions expire after 4 hours without a heartbeat. The next tool call registers the session again.

## Common skills and commands

- Skills: `ukar-onboarding`, `ukar-kanban`, `ukar-azure-sync`, `ukar-tla-spec`.
- Commands: `/check-azure`, `/setup-azure-workspace`, `/setup-team`.
