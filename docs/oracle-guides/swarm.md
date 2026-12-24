---
title: "swarm — parallel worker orchestration grouped by runId"
domain: workflows
tags: [swarm, parallel, worker, branch, agent, runid, run-seal, run-status, run-teardown, teammate, tmux, teamcreate, reap, opencode-v2, claude-code, agent-teams]
related_tools: [swarm_start, swarm_complete, swarm_fail, swarm_status, swarm_run-seal, swarm_run-status, swarm_run-teardown]
search_phrases:
  - how to start a swarm worker for a branch
  - how to mark a swarm worker as complete or failed
  - how to monitor parallel swarm worker status
  - how to run parallel agents on a card with swarm
  - how to get a snapshot of all active swarm workers
  - what is runId in swarm and why seal with swarm_run-seal
  - swarm run-seal runId worker grouping
  - how to list active swarm runs across sessions
  - how to force teardown of a stuck swarm run
  - swarm run-status run-teardown registrationToken
  - how to register and reap abandoned tmux TeamCreate teammates
  - swarm teammate-register reap-teammates tmux kill-server orphan process
  - how swarm_start works on OpenCode v2 and why it failed with invalid character '<'
  - how to start a swarm on Claude Code with Agent Teams and why the flag looks unset
  - why the swarm run server did not stop after swarm_run-seal
---

## swarm-overview

Swarm orchestrates parallel workers in Ukar. Each worker represents one agent that works in its own git branch. Use swarm when a card needs multiple independent agents in parallel.

The standard flow has four steps:

1. Call `swarm_start` to register each worker with `branch` and `runId`.
2. Run the workers in parallel.
3. Call `swarm_complete` or `swarm_fail` when each worker finishes.
4. Call `swarm_run-seal` after the last `swarm_start`.

Call `swarm_status` without parameters to get a snapshot of all active workers. Pass `workerId` to inspect one worker. The orchestrator creates workers, checks `swarm_status`, and merges branches after all workers complete.

`runId` groups workers from one batch (CD-SWARM-RUN-AGGREGATE). Pass the same `runId` to every `swarm_start`, `swarm_complete`, and `swarm_fail` call in that run. Call `swarm_run-seal` after you start the last worker. Without a seal, the run never completes even when all workers end.

Each `runId` starts one shared `opencode serve` process (CD-SWARM-OPENCODE-WIRING, EP-SWARM-OPENCODE-BACKEND). The first `swarm_start` for a new `runId` launches that process with a random port and password. Later `swarm_start` calls with the same `runId` reuse the same process. When a sealed run has only terminal workers, Ukar stops the process automatically. If `opencode` is absent from `PATH` or port allocation fails, `swarm_start` fails with a clear error. It leaves no dangling worker and emits no event.

`swarm_run-status` and `swarm_run-teardown` give cross-session control over run servers (CD-SWARM-RUN-OBSERVABILITY). Call `swarm_run-status` from any session to list runs with active servers or known workers. Call `swarm_run-teardown` to stop a stuck run server manually. Pass `registrationToken` matching the server `UKAR_AGENT_TOKEN`. The endpoint fails closed with 503 when the token is unset and 401 when it does not match.

## swarm-parameters

- `swarm_start`: requires `workerId`, `branch`, and `runId`. `workerId` must be unique in the swarm session. Generate a unique `runId` per run (for example, a UUID or `run-<cardId>`). Use that same `runId` on every worker call in the run.
- `swarm_complete`: requires `workerId` and `runId`. `cardRef` is optional and links the worker to a card.
- `swarm_fail`: requires `workerId` and `runId`. `reason` is optional, but include it for diagnosis.
- `swarm_status`: takes no required parameters. Without `workerId`, it returns `{workers: [{workerId, branch, status, cardRef}]}`. With `workerId`, it returns one worker state.
- `swarm_run-seal`: requires only `runId`. Calling it twice is idempotent and returns no error.
- `swarm_run-status`: takes no parameters. It returns `{runs: [{runId, port, workers, terminalWorkers, sealed}], count}`.
- `swarm_run-teardown`: requires `runId` and `registrationToken` (`<UKAR_AGENT_TOKEN>`). It is destructive and idempotent. A `runId` without an active server acts as a silent no-op like `StopServer`.

## swarm-example

```
# Orchestrator starts 3 parallel workers in the same run
swarm_start workerId="guide-cardtask" branch="feat/CD-1077-cardtask" runId="run-CD-1077"
swarm_start workerId="guide-sidetask" branch="feat/CD-1077-sidetask" runId="run-CD-1077"
swarm_start workerId="guide-swarm"    branch="feat/CD-1077-swarm"    runId="run-CD-1077"

# Seal the run to declare no more workers start for this run
swarm_run-seal runId="run-CD-1077"

# Monitor all workers
swarm_status
# Returns: {workers: [{workerId:"guide-cardtask", status:"running"}, ...]}

# Worker finished
swarm_complete workerId="guide-cardtask" runId="run-CD-1077" cardRef="CD-1077"

# Worker failed
swarm_fail workerId="guide-sidetask" runId="run-CD-1077" reason="invalid frontmatter — search_phrases missing - prefix"

# Check one worker
swarm_status workerId="guide-swarm"

# From any session: list active runs
swarm_run-status
# Returns: {runs: [{runId:"run-CD-1077", port:4123, workers:3, terminalWorkers:1, sealed:true}], count:1}

# Stop a stuck run manually
swarm_run-teardown runId="run-CD-1077" registrationToken="<UKAR_AGENT_TOKEN>"
```

## swarm-errors

- Duplicate `workerId` in `swarm_start` returns 422 (worker already exists).
- Unknown `workerId` in `swarm_complete`, `swarm_fail`, or `swarm_status` returns 404.
- Empty `branch` in `swarm_start` returns 400.
- Empty `runId` in `swarm_start`, `swarm_complete`, `swarm_fail`, `swarm_run-seal`, or `swarm_run-teardown` returns 400.
- Missing `workerId` in `swarm_fail` returns 400.
- `swarm_run-teardown` returns 503 when `UKAR_AGENT_TOKEN` is unset on the server.
- `swarm_run-teardown` returns 401 when `registrationToken` does not match.
- Workers do not persist across server restarts. After a restart, `swarm_status` returns empty, and `runId` groups and seals disappear.

## swarm-antipatterns

- Do not reuse one `workerId` for different workers. It causes a 422 collision.
- Do not reuse one `runId` across unrelated runs. It merges their worker groups.
- Do not skip `swarm_run-seal` after the last `swarm_start`. Completion detection never fires without a seal.
- Do not call `swarm_complete` before the worker finishes real work. Status only signals completion; it does not gate execution.
- Do not ignore failed workers in the snapshot. Retry or diagnose them before merging.
- Do not confuse `swarm` with `cardtask_dispatch`. Use `swarm` for explicit parallel agents. Use `cardtask` for the structured `decompose -> validate -> integrate` cycle.
- Do not use `swarm_run-teardown` for normal shutdown. Use it only for stuck runs. For normal shutdown, finish every worker and call `swarm_run-seal`.

## swarm-teammate-reap

`swarm.teammate-register {tmux_session, pids, owner?, card_id?, run_id?, purpose?}` registers a tmux/TeamCreate fleet in `envregistry` (`Kind=swarm-teammate`). Call it right after each `TeamCreate` in `/swarm-start`. Pass the tmux session name and the top-level PIDs of spawned teammates. Without this record, Ukar cannot see TeamCreate teammates. Claude Code exposes no listing API for TeamCreate teammates (unlike `claude agents --json`, which covers `--background` sessions). In a 2026-08-11 incident, a 17-day swarm left 6 Claude sessions and ~60 child processes visible only via `ps` or `btop`.

`swarm.reap-teammates {older_than_minutes?, registration_token}` terminates OS processes for registered `swarm-teammate` fleets older than the threshold. It runs `tmux kill-server -L <tmux_session>`, then sends `SIGKILL` to each registered PID. `kill-server` alone fails because Claude Code processes survive the tmux `SIGHUP`. The endpoint uses the same fail-closed `registration_token` (`UKAR_AGENT_TOKEN`) gate as `swarm_run-teardown` and `agent_instances-kill`. It returns 503 when unset and 401 when wrong. Without `older_than_minutes`, it reaps all registered fleets regardless of age (`MinAge=0`).

Unlike `swarm_run-teardown` (stops a shared `opencode serve` process) and `environment.registry-reap` (cleans dead registry rows), this tool owns process discovery and cleanup.

## swarm-opencode-v2

On OpenCode v2.3.x, `swarm_start` launches one `opencode serve` process for each `runId`. It checks readiness with `GET /api/session` (HTTP 200 with a JSON body). The legacy paths `/session` and `/session/status` return HTML pages, not JSON, so they cannot prove readiness.

The core reads the server version with `opencode --version` at each start because no HTTP path reports it. If a path returns HTML, `swarm_start` fails with method, path, content type, and server version. It kills the process, creates no worktree, emits no event, and leaves `runId` free to retry.

Support covers v2.3.x only. On other versions, errors name the detected version. See vault note `14-Domain-Design/opencode-v2-http-contract.md` for the HTTP contract.

## swarm-claude-code

On Claude Code, `/swarm-start-ukar` starts teammates only with Agent Teams active. Set `CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS=1` in the `env` block of `~/.claude/settings.json`. Claude Code reads it again at each spawn. Teammates do not start in non-interactive `-p` sessions.

Test the flag with the Claude Code `Bash` tool. Do not test it with `system_bash`. `system_bash` runs in `ukar-core`, which does not inherit the Claude Code environment and always reports the flag as unset.

Follow this flow:

1. Groom one card for each domain.
2. Call `swarm_start` for each card with the same `runId` (creates worktrees at `<repoRoot>/.ukar/worktrees/<cardId>`).
3. Call `swarm_run-seal` after the last `swarm_start`.
4. Call `TaskCreate` for each card.
5. Spawn each teammate with the `Agent` tool and a `name`.
6. Call `swarm_complete` or `swarm_fail` for each teammate.

No `TeamCreate` tool exists in this flow, and no swarm fallback runs without Agent Teams. Do not use `agent_spawn`; it writes a database row and starts no process.

## swarm-opencode-v2-run-end

`POST /api/session/{id}/prompt` returns when the server accepts input, not when the model finishes. A run ends when its session leaves `GET /api/session/active` and its idle time on `GET /api/session/{id}` is not older than the prompt. A model without a route fails after HTTP 200. Read `outcome` and the newest message, not the HTTP status of the prompt call. Today, `swarm_start` uses only the readiness check.

The run server stops within 10 seconds after both conditions hold: the run has a seal and every worker is terminal. Order does not matter. `swarm_run-seal` ends the run when the last worker already finished. The last worker event ends the run when the seal came first. `swarm_complete` and `swarm_fail` never stop the server while a sibling worker runs or the run lacks a seal.
