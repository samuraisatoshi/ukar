---
title: "context-todo - context session action items"
domain: tools
tags: [context, todo, action, session, priority]
related_tools: [context_todo-add, context_todo-complete, context_todo-list]
search_phrases:
  - how to add an action item to a context session
  - how to mark a session todo item as done
  - how to list all open todo items in a workspace
---

## context-todo

`context_todo` manages pending action items for the active work session.

- `context_todo-add`: creates an action item. `priority` ranges from 1 (highest) to 5 (lowest), default 3.
- `context_todo-list`: lists action items with an optional `status` filter (`open` by default, or `done`). Omit `status` to return all items.
- `context_todo-complete`: marks an item as `done` using the `id` from `context_todo-add` or `context_todo-list`.

## context-todo-parameters

- `context_todo-add`:
  - `workspace_id` and `content` (mandatory).
  - `priority` (optional): integer 1 to 5 (default 3).
  - `session_id` (optional): links the item to a session.
  - `tags` (optional): array of strings.
- `context_todo-list`:
  - `workspace_id` (mandatory).
  - `status` (optional): `open` or `done`. Omit to return all items.
- `context_todo-complete`:
  - `id` (mandatory): UUID from `context_todo-add` or `context_todo-list`. Takes no other parameters.

## context-todo-example

```
# Add high-priority action items
context_todo-add workspace_id="UKAR" content="create workspace-lifecycle.md" priority=1 tags=["oracle","EP-108"]
context_todo-add workspace_id="UKAR" content="run oracle.reindex" priority=2 session_id="sess_abc123"

# List open items
context_todo-list workspace_id="UKAR" status="open"
# Returns: [{id:"uuid-1", content:"create workspace-lifecycle.md", priority:1, status:"open"}, ...]

# Mark item as done
context_todo-complete id="uuid-1"

# List all items (open and done)
context_todo-list workspace_id="UKAR"
```

## context-todo-errors

- `context_todo-add` without `workspace_id` or `content` returns HTTP 400.
- Nonexistent `workspace_id` returns HTTP 404.
- `priority` outside 1 to 5 returns HTTP 422: `"priority must be between 1 and 5"`.
- `context_todo-complete` with nonexistent `id` returns HTTP 404.
- `context_todo-list` without `workspace_id` returns HTTP 400.
- Invalid `status` in `context_todo-list` returns HTTP 422.

## context-todo-antipatterns

- Do not use `context_todo` to replace kanban. Action items store volatile session memory, not persistent work items.
- Use `kanban_card-criteria-add` for card acceptance criteria, not `context_todo`.
- Do not leave open action items across sessions without checking their context. They apply to the session that created them.
- Do not leave every item at the default `priority=3`. Set explicit priorities so `context_todo-list` shows urgent work first.
