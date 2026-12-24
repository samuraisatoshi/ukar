---
title: "context-session — workspace context sessions"
domain: workflows
tags: [context, session, checkpoint, note, search]
related_tools: [context_session-start, context_session-finish, context_session-list, context_checkpoint, context_checkpoint-list, context_note-add, context_search]
search_phrases:
  - how to start a workspace context session
  - how to save a checkpoint during an active session
  - how to finish and archive a context session
  - how to add a note to a context session
  - how to search notes and context in a workspace
  - how to list active context sessions in a workspace
---

## context-session-overview

Context sessions provide short-term memory in Ukar for each work session.

- `context_session-start workspaceId="MYWSP" purpose="CD-XXX: <title>"` starts a session and returns `sessionId`. Use that `sessionId` in all later calls.
- `context_checkpoint sessionId="<id>" content="<current state>"` saves a mid-session checkpoint.
- `context_checkpoint-list session_id="<id>"` lists all checkpoints in order.
- `context_note-add workspaceId="MYWSP" content="<note>"` adds a note to the workspace or session.
- `context_search workspaceId="MYWSP" q="<query>"` searches notes and context.
- `context_session-finish sessionId="<id>" summary="<summary>"` finishes and archives the session.
- `context_session-list workspaceId="MYWSP"` lists all sessions in the workspace.

## context-session-parameters

- `context_session-start`:
  - `workspaceId` and `purpose` (mandatory).
  - `agentName` (optional): agent identifier.
  - `sessionType` (optional): session type.
  - `whereBinding` (optional): branch or current working directory.
- `context_checkpoint`:
  - `sessionId` and `content` (mandatory).
  - `currentAction` (optional): current action description.
  - `planState` (optional): current plan state.
- `context_checkpoint-list`:
  - `session_id` (mandatory): session identifier.
- `context_note-add`:
  - `workspaceId` and `content` (mandatory).
  - `sessionId` (optional): links the note to a specific session.
  - `tags` (optional): tag list.
  - `type` (optional): note category.
- `context_search`:
  - `workspaceId` and `q` (mandatory).
  - `noteType` (optional): filters by note type.
  - `tags` (optional): filters by tags (string, not array).
- `context_session-finish`:
  - `sessionId` (mandatory).
  - `summary` (optional, recommended): session summary.
- `context_session-list`:
  - `workspaceId` (mandatory).

## context-session-example

```
# Start session
context_session-start workspaceId="UKAR" purpose="CD-1078: oracle guides workspace"
# Returns: {sessionId: "sess_abc123", ...}

# Save mid-session checkpoint
context_checkpoint sessionId="sess_abc123" content="Created workspace-lifecycle.md, starting context-session.md" currentAction="write guides"

# Add note
context_note-add workspaceId="UKAR" content="oracle.reindex took 33s in this session" sessionId="sess_abc123" tags=["performance","oracle"]

# Search notes
context_search workspaceId="UKAR" q="oracle reindex"

# List sessions
context_session-list workspaceId="UKAR"

# List checkpoints
context_checkpoint-list session_id="sess_abc123"

# Finish session
context_session-finish sessionId="sess_abc123" summary="Created 3 oracle guides for EP-108 W1"
```

## context-session-errors

- `context_session-start` without `workspaceId` or `purpose` returns HTTP 400.
- Nonexistent `workspaceId` returns HTTP 404.
- `context_checkpoint` with invalid `sessionId` returns HTTP 404.
- `context_note-add` without `content` returns HTTP 400.
- `context_search` without `q` returns HTTP 400.
- `context_session-finish` on an already finished session returns HTTP 422: `"session already finished"`.
- `context_checkpoint-list` with invalid `session_id` returns HTTP 404.
- An expired or missing session returns HTTP 404.

## context-session-antipatterns

- Call `context_session-start` at the start of every significant work session. It is the mandatory session lifecycle hook (`CLAUDE.md`).
- Include `summary` in `context_session-finish`. Future sessions rely on that summary.
- Do not store secrets or credentials with `context_note-add`.
- Do not confuse `context_session` with `workspace_set-context`. `context_session` stores session memory. `workspace_set-context` stores a persistent workspace key-value blob.
