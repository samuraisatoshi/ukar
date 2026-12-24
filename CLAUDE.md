# CLAUDE.md — Claude Code Adapter For Ukar

Claude Code reads this file at each start. It stays short on purpose.

## Rules
- Fetch `ukar://agents` when you need a rule. Its source is the folder `docs/agent-rules/`. Other notes are in `UKAR.md`.
- Writing: ASD-STE100 English. See the Writing rule section of `ukar://agents`.
- Operational flows use the slash commands in `.claude/commands/*-ukar.md`.

## Claude Code runtime
- MCP config: `~/.claude.json` or `.claude/settings.json`, under `mcpServers`.
- Guardrail hooks: `scripts/hooks/guardrails.js` and `scripts/hooks/kanban-gate-check.js`.
- Session and A2A hooks: `scripts/hooks/ukar-session-context.js`, `a2a-session.js`, `a2a-receive.js` and `a2a-stop.js`.
- Restart Claude Code after a change of the MCP bundles or the settings.
- Start session work with `context_session-start`. Save a checkpoint with `/context-checkpoint-ukar`.
