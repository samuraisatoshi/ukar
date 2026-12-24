Regenerate the `AGENTS.md` file in the project root as a thin OpenCode adapter.

`AGENTS.md` loads at each OpenCode start, so it stays short: at most about 250 tokens. It holds no rule. The rules live in `docs/agent-rules/` and in the MCP resource `ukar://agents`. The setup details live in `docs/opencode-adapter.md`.

Steps:
1. Read the current `AGENTS.md` (`mcp__ukar-code__file_read`) to see which sections exist.
2. Write these sections and no other:
   - Rules: a pointer to `ukar://agents` and to `docs/agent-rules/`, the one-line pointer to the Writing rule section of `ukar://agents`, and two reminder lines (the card gate, and search before read). OpenCode does not receive the session kernel, so it keeps those two lines here.
   - OpenCode: the MCP config path, the governance plugin path, the tool-name spelling by host, and a pointer to `docs/opencode-adapter.md`.
3. Do not paste a rule, a guardrail list, a design limit, a branch model or a commit format. Each of those has one home in `docs/agent-rules/`.
4. Run `scripts/agent-rules-audit.sh`. It must report no repeated sentence and no conflicting value.
5. Report the sections that you changed and the token count that the audit prints.

> Authoring note: `AGENTS.md` is a managed `.md`. Write it with `mcp__ukar-code__file_write-section` (per heading) or the native editor for a full rewrite. Never use `cat >` for it.
