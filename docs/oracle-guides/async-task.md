---
title: "async-task - Long-running asynchronous tasks in Ukar"
domain: tools
tags: [async, task, submit, cancel, get, message, background, long-running, ukar-code]
related_tools: [task_submit, task_get, task_cancel, task_message]
search_phrases:
  - how to submit an asynchronous task in Ukar
  - how to check the result of a background task in Ukar
  - how to cancel a running task in Ukar
  - how to send a message to an active task in Ukar
  - async task submit get cancel message long-running background Ukar
---

## async-task

Use these tools to manage long-running background tasks in `ukar-code`.

- `task_submit workspaceId="W"`: sends a task to run in the background. It returns `task_id` immediately without waiting.
- `task_get workspaceId="W" task_id="<id>"`: returns task status and result.
- `task_cancel workspaceId="W" task_id="<id>"`: cancels a running task.
- `task_message workspaceId="W" task_id="<id>"`: sends mid-run input to interactive tasks (for example, approving an intermediate step).

## async-task-parameters

### `task_submit`

- `workspaceId`: required.
- `command`: required (what to run).
- `args`: optional object (parameters for `command`).
- `timeout_ms`: optional.
- `notify_on_complete`: optional boolean (sends A2A notification to the sender on completion).
- Returns: `{task_id, status: "pending", submitted_at}`.

### `task_get`

- `workspaceId` and `task_id`: required.
- Returns: `{task_id, status: "pending|running|completed|failed|cancelled", result?: any, error?: string, started_at, completed_at}`.

### `task_cancel`

- `workspaceId` and `task_id`: required.
- `reason`: optional string.
- Returns: `{cancelled: bool, task_id}`.

### `task_message`

- `workspaceId`, `task_id`, and `message`: required.
- Returns: `{delivered: bool, task_id}`.

## async-task-example

```
# Submit a domainmap analysis in the background
task_submit workspaceId="UKAR" command="domainmap.analyze-async" args={"root_path":"internal/"} notify_on_complete=true
# Returns: {task_id:"task-dm-001", status:"pending", submitted_at:"..."}

# Check status
task_get workspaceId="UKAR" task_id="task-dm-001"
# Returns: {task_id:"task-dm-001", status:"running", started_at:"..."}
# After completion: {status:"completed", result:{entity_count:342, ...}, completed_at:"..."}

# Cancel a slow task
task_cancel workspaceId="UKAR" task_id="task-dm-001" reason="analysis no longer needed"

# Send input to an interactive task (for example, step approval)
task_message workspaceId="UKAR" task_id="task-deploy-001" message="approve"
```

## async-task-errors

- `task_get` with unknown `task_id`: returns 404.
- `task_cancel` on a `completed` or `cancelled` task: returns 422 `"task not cancellable"`.
- `task_message` on a task without mid-run input support: returns 422 `"task does not accept messages"`.
- `task_get` on a `failed` task: returns `{status:"failed", error:"<error message>"}` with no HTTP error. Read the `error` field.

## async-task-antipatterns

- Do not poll `task_get` in a tight loop. Set `notify_on_complete=true` and wait for the A2A notification.
- Check `task_get` before calling `task_cancel`. A `completed` task needs no cancel.
- Do not treat `task_message` as a general control channel. It works only on tasks built for input. Verify status is `running` first.
- Do not submit duplicate tasks for the same `command`. Check for an existing `pending` or `running` task to avoid duplicate side effects.
