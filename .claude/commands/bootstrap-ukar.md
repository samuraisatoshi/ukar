# Bootstrap Ukar

Initialize this workspace for use with the Ukar MCP Plugin.

## Steps

1. Call `mcp__ukar-system__bootstrap` with no arguments (uses current workspace directory automatically)
2. Report what was created or already existed:
   - AGENTS.md status
   - Directories created
   - `config/ukar.yaml` status
   - Claude Code settings updated (`~/.claude/settings.json`)
   - Global commands installed (`~/.claude/commands/`)
   - Workspace commands created (`.claude/commands/`)
   - `CLAUDE.md` status
   - This enables `rag-oracle-search` to return tool usage guidance in all sessions
   - Operation is idempotent — safe to run multiple times
4. If `CLAUDE.md` was created, inform the user they can customize it for their project
5. If Claude Code settings were updated, inform the user they may need to restart Claude Code for the MCP server registration to take effect

## Hook policies (guardrails.js)

| Policy | Trigger | Action |
|---|---|---|
| `file.block-csv-read` | Read on `.csv` | → `mcp__ukar-data__data_csv-query` |
| `file.block-yaml-read` | Read on `.yaml/.yml` | → `mcp__ukar-data__data-yaml-get` |
| `file.block-env-read` | Read on `.env` | blocked (security) |
| `file.block-md-direct-read` | Read on `.md` | → `file_read-section` / `vault_read-section` |
| `file.block-bash-read` | `cat/head/tail` on source files | → `rag_snippet` / `file_read` |
| `shell.block-force-push` | `git push --force` | blocked |
| `shell.block-direct-postgres` | `psql` direct | blocked |
| `security.block-env-dump` | `env`/`printenv`/`export -p` | blocked |
| `security.block-sensitive-file-read` | Read on `.pem`/`.key`/credentials | blocked |
| `git.block-protected-branch` | Write/Edit/commit on `main`/`staging` | → create feature branch |

Emergency bypass: `/recovery-mode on` suspends all policies for the session.


## Notes

- All operations are idempotent — safe to run multiple times
- `register.js` supports `--dry-run` to preview changes and `--remove` to uninstall
- After bootstrapping, use `/healthcheck` to verify environment readiness


- Governance + MCP topology are injected per session by the `ukar-session-context` SessionStart hook (installed globally via `scripts/register.js`). Consumer projects need **no static AGENTS.md** — the hook delivers routing + critical guardrails + live workspace state dynamically; depth on demand via `rag_oracle-search domain="governance"`.