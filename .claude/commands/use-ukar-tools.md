Use Ukar MCP tools instead of native Claude Code tools to save tokens and stay within context limits.

## Rule

**Always prefer `mcp__ukar-*__*` tools over native Read/Grep/Glob/Bash equivalents.** A PreToolUse guardrail (`scripts/hooks/guardrails.js`) blocks native reads of managed file types — use the mapped tool below.

| Instead of | Use |
|---|---|
| Read (any source file) | `mcp__ukar-code__file_read` (line range) |
| Read a `.md` section | `mcp__ukar-code__file_read-section` (by heading) |
| Read a vault `.md` | `mcp__ukar-code__vault_read-section` |
| Read `.yaml` / `.yml` | `mcp__ukar-data__data-yaml-get` |
| Read `.csv` | `mcp__ukar-data__data_csv-query` |
| Read `.toml` | `mcp__ukar-data__toml_get` |
| Grep / Agent search | `mcp__ukar-data__rag_search` or `mcp__ukar-data__rag_snippet` |
| Agent(Explore) over codebase | `mcp__ukar-data__rag_search` then `mcp__ukar-data__rag_snippet` |
| Grep for tool/methodology usage | `mcp__ukar-data__rag_oracle-search` |
| Edit vault `.md` | `mcp__ukar-code__vault_write-section` |
| Edit a source file | `mcp__ukar-code__file_edit-lines` / `file_edit-symbol` |

## Why

- Ukar tools return only the relevant chunk — not the whole file.
- Native Read/Grep load entire files or spawn subprocesses — 3–10× more tokens.
- The guardrail blocks `cat`/`head`/`tail` and native `Read` on managed types; the mapped tools are the supported path.
- After `/compact`, this instruction is lost — run `/use-ukar-tools` to restore.

## Quick reference

```
rag_search query="..."                  — semantic search across indexed source
rag_snippet query="..." path="..."       — a specific symbol/chunk from a file
rag_oracle-search query="..."            — tool usage guides + methodology docs
file_read path="..." offset=N limit=N    — read a file with a line range
file_read-section path="..." heading="..." — read a .md section by heading
vault_read-section path="..." heading="..." — read a vault doc section
```

> If a file is not indexed, fall back to `file_read` with explicit `offset`/`limit`.
> Emergency: `/recovery-mode on` suspends the read-blocking guardrails.
