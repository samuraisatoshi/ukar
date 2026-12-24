---
title: "system-bash-core: synchronous and asynchronous bash command execution in Ukar"
domain: tools
tags: [bash, system, async, shell, command, output, status, ukar-system]
related_tools: [system_bash, system_bash-async, system_bash-cancel, system_bash-list, system_bash-output, system_bash-status]
search_phrases:
  - how to run a bash command in Ukar via MCP
  - how to run an asynchronous bash command in Ukar
  - how to read output from an asynchronous bash command in Ukar
  - how to check status of a background bash job in Ukar
  - how to cancel a running bash command in Ukar
  - difference between system_bash and system_bash-async in Ukar
---

## system-bash-core

These `ukar-system` tools run shell commands:

- `system_bash`: runs a bash command synchronously. It waits for completion and returns `stdout`, `stderr`, and `exit_code`. Use it for fast commands (seconds).
- `system_bash-async`: starts a command in the background and returns `job_id` immediately. Use it for long commands.
- `system_bash-status`: checks the state of an async job (`running|done|failed|cancelled`).
- `system_bash-output`: reads accumulated output from an async job. Call it before completion for partial output.
- `system_bash-cancel`: cancels a running async job.
- `system_bash-list`: lists active and recent async jobs in the workspace.

## system-bash-core-parameters

- `system_bash`: requires `workspaceId` and `command`. Optional: `timeout_seconds` (default 30s; exceeding it returns an error) and `env` object.
- `system_bash-async`: requires `workspaceId` and `command`. Optional: `env` and `workdir`. Returns `{job_id, status}` immediately.
- `system_bash-status`: requires `workspaceId` and `job_id`. Returns `{status: pending|running|done|failed|cancelled, exit_code, log_path, started_at, finished_at}`.
- `system_bash-output`: requires `workspaceId` and `job_id`. Optional: `lines` (last N lines, default 200). Returns `{lines, truncated}`.
- `system_bash-cancel`: requires `workspaceId` and `job_id`. Optional: `signal` (default `SIGTERM`).
- `system_bash-list`: requires `workspaceId`. Optional: `status_filter` (`running|done|failed|all`, default `all`).

## system-bash-core-example

```text
# Run a synchronous command
system_bash workspaceId="UKAR" command="git log --oneline -5"
Output: {stdout:"9dff0c2 feat(CD-1091)...\n...", stderr:"", exit_code:0}

# Start a long-running async command
system_bash-async workspaceId="UKAR" command="go test ./... -timeout 120s"
Output: {job_id:"job-xyz789", pid:67890}

# Check job status
system_bash-status workspaceId="UKAR" job_id="job-xyz789"
Output: {job_id:"job-xyz789", status:"running", elapsed_seconds:12}

# Read partial output while running (last N lines)
system_bash-output workspaceId="UKAR" job_id="job-xyz789"
Output: {lines:["ok  github.com/ukar/ukar/...","ok  ..."], truncated:false}

# Limit output to the last 100 lines
system_bash-output workspaceId="UKAR" job_id="job-xyz789" lines=100

# List running jobs
system_bash-list workspaceId="UKAR" status_filter="running"

# Cancel a job
system_bash-cancel workspaceId="UKAR" job_id="job-xyz789"

# Run a synchronous command with a longer timeout
system_bash workspaceId="UKAR" command="npm run build" timeout_seconds=120
```

## system-bash-core-errors

- `system_bash` timeout exceeded returns 408 (`"command timed out"`).
- `system_bash-status` with unknown `job_id` returns 404.
- `system_bash-output` on a job without output returns `{lines: [], truncated: false}`.
- `system_bash-cancel` on a finished job returns 404 (`"job not running"`).
- `system_bash` with non-zero `exit_code` still returns HTTP 200. Check `exit_code` and `stderr` in the body.
- Missing command in `PATH` returns `exit_code: 127` and `stderr: "command not found"`.

## system-bash-core-antipatterns

- Do not run commands over 30s with `system_bash`. Use `system_bash-async` and poll `system_bash-status`.
- Do not assume async jobs lack tracking. Use `system.bash-status` and `system.bash-output` (`ukar-system`), not `workspace.bash-*`.
- Follow the async flow: submit with `system.bash-async`, poll `system.bash-status` until `done|failed`, then read `system.bash-output`.
- Do not ignore `exit_code`. `system_bash` returns HTTP 200 on process failure. Check `exit_code: 0` before you assume success.
- Do not run interactive commands that wait for `stdin` with `system_bash`. Use `pty_session-*`.
- Do not run destructive commands without user confirmation. `system_bash` runs on the real host shell with high blast radius.
