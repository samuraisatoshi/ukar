# AGENTS.md — OpenCode Adapter For Ukar

OpenCode reads this file at each start. It stays short on purpose. The plugin injects only the first line of the session kernel, so the reminders below stay here.

## Rules
- The rules are in `docs/agent-rules/`. OpenCode reads them on demand as `ukar://agents`.
- Topics: lifecycle, tool routing, design, git and writing.
- Text rule: ASD-STE100 English. The Writing rule section of `ukar://agents` has the details.
- Card gate: run `kanban_next-step` first. Change no file unless a card is in `doing`.
- Search before you read: `domainmap_rag-search`, then `file_read-section`. Use the typed Ukar tools for file and shell work.

## OpenCode
- MCP config: `~/.config/opencode/opencode.json` or the project `opencode.json`, under `mcp`.
- Governance plugin: `.opencode/plugins/ukar.ts`. Restart the session after a change of the bundles or the config.
- Tool names: OpenCode writes `<server>_<tool>`. Claude Code writes `mcp__<server>__<tool>`.
- Setup, troubleshooting, skills and commands: `docs/opencode-adapter.md`.
