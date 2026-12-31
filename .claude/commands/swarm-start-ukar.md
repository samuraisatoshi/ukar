Start a swarm: several Claude Code teammates work on separate domains of one objective. Each teammate has its own git worktree.

**Host.** This command is the Claude Code path. Do not use it from OpenCode. The OpenCode headless path is not built yet (card CD-SWARM-HOST-AWARE-BACKEND). A changed command file loads only in a new Claude Code session: the `Skill` tool serves the text read at session start.

**Prerequisite.** Agent Teams must be on: `CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS=1` in the `env` block of `~/.claude/settings.json`. Claude Code reads it again at each spawn, so a restart is not needed. Check it with the Claude Code `Bash` tool: `test -n "$CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS"`. Do NOT check it with `system_bash`: the `ukar-core` process does not inherit the Claude Code environment, so it always reports the flag as unset. If the flag is off, stop and say this one sentence: "Agent Teams are off: set CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS=1 in the env block of ~/.claude/settings.json." Teammates do not start in non-interactive (`-p`) sessions.

---

## Procedure

1. Parse the domains from the user input. If none are given, infer 2 to 4 domains from the objective.
2. For each domain, create and groom one card with `mcp__ukar-kanban__kanban_card-create`. Add the scope doc, the acceptance criteria, the estimate, the epic and the sprint. Run `mcp__ukar-kanban__kanban_grooming-validate`. Assign an agent with `mcp__ukar-kanban__kanban_card-assign`. Move the card to `doing` with `mcp__ukar-kanban__kanban_card-move`. If you are not sure of the next step, call `mcp__ukar-kanban__kanban_next-step`.
3. Choose one `runId` for the whole swarm, for example `run-<objective-slug>`. Every worker of the swarm uses it.
4. For each card, call `mcp__ukar-kanban__swarm_start` with `workerId` = the card id, `branch` = `ukar/<cardId>` and the `runId`. The call creates the worktree at `<repoRoot>/.ukar/worktrees/<cardId>` and records the worker. If the call fails, no worktree exists and no worker is recorded. Fix the cause named in the error and call it again.
5. After the LAST `swarm_start`, call `mcp__ukar-kanban__swarm_run-seal` with the `runId`. Without the seal, the run never ends.
6. If the `TaskCreate` tool is in your tool list, call it for each card with the card id, the domain boundary and the owned file paths. If it is not in the list, skip this step. The card and the `swarm_start` record are the task record. The swarm ran without it on 2026-11-29.
7. Spawn one teammate per card: call the `Agent` tool with a `name` (use the card id) and subagent type `claude`. There is no `TeamCreate` tool. A team forms when you spawn a teammate with a `name`. The prompt must hold: the card id, the scope doc path, the acceptance criteria, the owned files, the worktree path `<repoRoot>/.ukar/worktrees/<cardId>`, and "do not change Kanban state". The teammate runs `cd <worktreePath>` before any git or npm command.
8. When a teammate reports done, call `mcp__ukar-kanban__swarm_complete` with `workerId`, `runId` and `cardRef` (the card id). When a teammate fails, call `mcp__ukar-kanban__swarm_fail` with `workerId`, `runId` and `reason`. When the run is sealed and all workers are terminal, the core stops the run server and removes the worktrees. The branch `ukar/<cardId>` stays. Delete it when you no longer need it.
9. Watch the swarm with `mcp__ukar-kanban__swarm_status` (workers) and `mcp__ukar-kanban__swarm_run-status` (runs). Merge with `/swarm-merge-ukar`.
10. Report this table: | Domain | Card | Teammate | Worktree | Task | Status |

---

## No Agent Teams: no swarm fallback

There is no working fallback. Do NOT use `agent_spawn`: it writes a database row and starts no process (card CD-A2A-SPAWN-WIRING). To work on one domain in the same session, call the `Agent` tool with the card scope as the briefing, and do not call it a swarm.

---

Rules:
- No implementation without a card in `doing`.
- Each worker owns a distinct set of files. No overlap.
- **Worktree isolation**: every teammate runs inside its worktree (`.ukar/worktrees/<cardId>` on `ukar/<cardId>`). Never `git checkout` outside the worktree. Never use `--force`. The teammate pushes its own `ukar/<cardId>` branch. No shared working copy.
- Do not bypass Kanban or gate requirements.
- **PR target policy**: swarm agents must create PRs to `staging` only, never directly to `main`. Set `azure-sync.prTargetPolicy: staging-only` in `config/ukar.yaml` to enforce this automatically. Only a release agent or a human merges `staging → main`.
- **Max open PRs**: the default limit is 1 active PR per target branch (`azure-sync.maxOpenPrsPerTarget: 1`). Merge or abandon open PRs before you create new ones, to prevent merge conflict accumulation.
- **Collective episodic memory (when MANS is enabled)**: call `context_pack` with `include_precheck: true` (or `episodic_precheck`) before starting workers, pass the canonical topic and idempotency prefix in each teammate prompt, record failed attempts with exact technical tokens first, and triage quarantined worker completions with `episodic_quarantine-review` before merging.
