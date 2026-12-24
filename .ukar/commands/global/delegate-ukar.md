---
description: Runs the Ukar Delegated Execution Protocol (pipeline roadmap → epic → card → card-task → sprint)
---
Run the Ukar **Delegated Execution Protocol**. Follow the current workspace priorities through the pipeline `roadmap → epic → card → card-task → sprint`. The Ukar MCP resolves the current workspace from `cwd`. Assign each card-task to one dedicated teammate.

This command is self-contained. The Ukar `bootstrap` syncs it from `.ukar/commands/global/` in the `ukar-core` repository. Edit the source file there, never here. If the session runs inside an Ukar workspace with `.ukar/commands/delegated-execution.md`, read it for extended details. Use the relative path with `mcp__ukar-code__file_read`. Otherwise, use the protocol below.

## Operational protocol

1. **Governance**: Run `kanban_next-step` before any lifecycle action.
   - Rule G-1 allows one epic in `in_progress`.
   - A card in `doing` requires grooming, a sprint, an agent, and at least one cardtask.
   - Grooming requires at least two criteria and either a scope doc or a description of at least 280 characters.
   - Assign cards to a sprint before you activate the sprint. An active sprint freezes its cards.
   - Keep each cardtask atomic with one deliverable and at most six ACs.
   - Keep `unit_name` free of ` + `, `,`, and `;`.
2. **Orchestrator quality gate**: Treat output from a smaller model as a proposal. Examples include fast-track, auto-groom, and auto-derived decompose output. Review criteria, scope, and decomposition before `ready` or dispatch. Deterministic gates check structure, not semantic quality.
3. **Delegation**: Assign each card-task in `doing` to one teammate through the Agent tool with `model: "sonnet"`. Define the persona and skills for that deliverable. Put the Ukar tool mandate in the teammate prompt:
   - Codebase search: use `mcp__ukar-code__domainmap_rag-search`, `domainmap_query`, `domainmap_where-is`, and `lsp_workspace-symbols`. Never use native Grep, Glob, or find tools.
   - Filesystem: use `mcp__ukar-code__file_read`, `file_read-section`, `file_edit-lines`, `file_edit-symbol`, `file_create`, and `file_search`. Never use native Read, Edit, or Write tools.
   - Use `vault_*` tools for vault `.md` files. Use `rag_oracle-search` when you do not know a tool.
   - Teammates never run git commands and never edit `scripts/hooks/`.
   - Keep each file at 550 LOC or fewer. Follow SOLID and DDD rules.
   - Require a final report with files, LOC, design notes, and real test results.
4. **Verification**: Reproduce the build, vet, and tests for each claim before `cardtask_validate`. Inspect the diff. You commit each card. Teammates never commit. Run tasks in parallel only on disjoint paths.
5. **Propose-then-apply**: Run every tool that edits or deletes vault docs in proposal mode. Apply changes only after explicit user approval.

`$ARGUMENTS` (optional): target epic or card (for example, `EP-XXX` or `CD-XXX`). Leave it empty to use current board priorities (`kanban_board-view` and `roadmap_view`).

Start now. List the current state: epic in `in_progress`, cards in `doing`, and pending cardtasks. Continue with the next pipeline action. Do not ask for confirmation on reversible steps.
