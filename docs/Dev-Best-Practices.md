# Dev Best Practices

These rules apply to humans and agents in an UKAR-governed workspace. The `PreToolUse` guardrail hook (`scripts/hooks/guardrails.js`) enforces most rules. Claude Code and OpenCode use the same policy engine. The hook blocks violating tool calls instead of accepting them.

## 1. Change no code without an active cardtask

Every code or doc change requires a kanban card in `doing` and a cardtask in `doing`. Follow this lifecycle:

```
kanban_next-step card_id="CD-XXX"   # check the next valid state transition
  → grooming → criteria-add (≥1 real acceptance criterion) → grooming-validate
  → cardtask_decompose → ready → sprint-create/assign/activate → doing
  → cardtask_move ready→doing (per task) → do the work → cardtask_validate
  → cardtask_integrate (after all tasks pass validation) → criteria-meet (per index)
  → review → tested → done → workspace_kb-add (if you learned something non-obvious)
```

This rule applies to one-line fixes and full features. Use `kanban_fast-track` only for trivial changes. When unsure, open a full card. The hook checks `Edit`, `Write`, `Bash`, `python3`, and `sed` writes to code files. Shell commands cannot bypass this hook.

**Exception:** Pure operations or infrastructure work without code or doc artifacts tracks in `system-tasks`, not a kanban card. Examples include restarting a service or checking logs.

## 2. Use Ukar tools instead of native tools

Use Ukar tools for all resources that the platform manages.

| Need | Use | Do not use |
|---|---|---|
| Search the codebase | `domainmap_query` / `domainmap_where-is` / `rag_search` | `grep` / `find` |
| Read or write a tracked file | `mcp__ukar-code__file_*` | `Read` / `Edit` / `cat` / `sed` |
| Read or write an Obsidian vault doc | `vault_read-section` / `vault_write-section` | `Read` / `Write` on the `.md` |
| Send cross-session messages | `agent_roster` + `agent_send` (A2A) | ad-hoc files or polling |

**Exception:** `file_*` cannot see files outside the UKAR-managed tree because of `FILE_BASE_PATH` sandboxing. Use native tools for dotfiles or a detached `git worktree` under `/tmp`.

## 3. Look up information in order

When blocked or facing a repeated problem, follow this order:

```
workspace_kb-search → workspace_tip-search → rag_oracle-search → implement → workspace_kb-add (draft)
```

For tool discovery, see [Oracle](/Oracle). To find which MCP server owns a tool, see [Multi-MCP](/Multi-MCP). Do not load schemas before you need them. Use `ToolSearch` to fetch deferred tool schemas right before the call.

## 4. Compose aggregate queries instead of dumping lists

For analysis, reports, or audits across many items, do not load raw lists into context. Write a script that composes Ukar tools, filters and aggregates data, and returns only the summary. This `code-execution` pattern (EP-071) uses about 99% less context than raw MCP calls.

## 5. Enforce workspace isolation

- `cwd` resolution (`X-Ukar-Workspace`) binds each session to one workspace. Pass `workspace_id` explicitly when a tool accepts it and scope is uncertain.
- Cross-workspace access is read-only. You can search and analyze another workspace. Do not mutate it directly. Send a request through A2A to the session that owns that workspace.
- Treat A2A claims from another session as hypotheses until you verify them. An envelope with `verified=no` marks an unverified claim.

## 6. Ask for confirmation before hard-to-reverse actions

The guardrail hook blocks destructive infrastructure actions and secret commits automatically. For other risky actions, ask the user first.

- Confirm before force-push, `git reset --hard`, or discarding uncommitted work. Previous authorization does not apply to later actions or narrower subtasks.
- Confirm before restarting a shared service (`ukar-core`). A restart can cancel in-flight work from another session. A successful rebuild does not authorize a restart.
- Do not edit `scripts/hooks/` or guardrail policy files during routine tasks. Only the platform owner changes them.

## 7. Use a clean worktree instead of a dirty branch

Check your branch status before you edit files. If the branch lags behind `dev` or holds unrelated changes, do not edit on it. Create a detached worktree from the target branch (`git worktree add --detach /tmp/... origin/dev`). Copy only your files into it. Commit, push, and open a PR from that worktree. This pattern keeps PRs small and isolated.

## 8. Close the loop

- Validate each cardtask with real `go build`, `go vet`, and `go test` runs (or stack equivalents). Do not rely on diff reading alone.
- When a session ends or a card closes, record non-obvious findings with `workspace_kb-add` or `handoff_generate`. The next session starts from those records.
- Verify sub-agent reports before you act on them. Check PR existence, test results, and file contents directly.

See also: [Legacy-Codebase-Bootstrap](/Legacy-Codebase-Bootstrap) for applying these rules to unfamiliar legacy codebases.
