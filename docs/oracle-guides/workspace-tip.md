---
title: "workspace-tip - operational tips for a workspace (CRUD)"
domain: tools
tags: [workspace, tip, knowledge, session, bulk, update, crud]
related_tools: [workspace_tip-add, workspace_tip-update, workspace_tip-list, workspace_tip-search, workspace_tip-session-load, workspace_tip-delete, workspace_tip-bulk-load]
search_phrases:
  - how to add an operational tip to a workspace
  - how to search relevant tips for a work session
  - how to load tips into the session context
  - how to edit or fix a tip while keeping id and created_at (workspace_tip-update)
---

## workspace-tip

Workspace tips store short operational advice with no draft/publish lifecycle. Use them for patterns, pitfalls, and best practices.

- `workspace_tip-add workspace_id="MYWSP" content="<tip>"` creates a tip. Optional `category` accepts `functional`, `decisional`, or `operational`.
- `workspace_tip-update workspace_id="MYWSP" tip_id="<id>" content="<new>"` edits `content` and `category` in place (`CD-KB-TIP-CRUD`). It keeps `id` and `created_at` and re-indexes search. Use it instead of delete plus add-new.
- `workspace_tip-list workspace_id="MYWSP"` lists all tips and accepts an optional `category` filter.
- `workspace_tip-search workspace_id="MYWSP" query="..."` runs semantic top-k search over tips (optional `k`).
- `workspace_tip-session-load workspace_id="MYWSP"` loads top-k tips as a markdown block. Call it at session start to surface operational knowledge.
- `workspace_tip-bulk-load workspace_id="MYWSP" tips=[{content:"...", category:"..."}]` adds multiple tips at once. It returns `{added, skipped}`, where `skipped` counts `content_hash` duplicates.
- `workspace_tip-delete id="<tip-id>"` deletes a tip permanently using the ID from add or list.

## workspace-tip-parameters

- `workspace_tip-add`: Requires `workspace_id` and `content`. Optional `category` enum: `functional|decisional|operational`.
- `workspace_tip-update`: Requires `workspace_id`, `tip_id`, and `content`. Optional `category` defaults to `functional`. It keeps `id` and `created_at` and re-indexes search.
- `workspace_tip-list`: Requires `workspace_id`. Optional `category`.
- `workspace_tip-search`: Requires `workspace_id` and `query`. Optional `k` (the default varies).
- `workspace_tip-session-load`: Requires `workspace_id`. Optional `k`.
- `workspace_tip-bulk-load`: Requires `workspace_id` and `tips` (array of `{content, category}`). `content_hash` prevents duplicate inserts automatically.
- `workspace_tip-delete`: Requires `id` (the tip ID).

## workspace-tip-example

```text
# Add a tip
workspace_tip-add workspace_id="UKAR" content="use -mod=mod when vendor/modules.txt is stale" category="operational"
# Returns: {id: "tip-uuid", content_hash: "...", created_at: "..."}

# Edit the tip in place (keeps id/created_at and re-indexes)
workspace_tip-update workspace_id="UKAR" tip_id="tip-uuid" content="use GOFLAGS=-mod=mod when the build reports inconsistent vendoring" category="operational"

# Search (reflects the edit)
workspace_tip-search workspace_id="UKAR" query="vendoring mod build"
```

## workspace-tip-errors

- `workspace_tip-add` without `workspace_id` or `content`: `400`.
- Non-existent `workspace_id`: `404`.
- Invalid `category`: `422`.
- `workspace_tip-update` without `tip_id` or `content`: `400`. Non-existent `tip_id`: `404`. Duplicate `content_hash` matching another tip in the workspace: `409`.
- `workspace_tip-bulk-load` with empty `tips` array: `400`.
- Duplicate `content_hash` during add or bulk load: skips creation and increments `skipped`.
- `workspace_tip-delete` with non-existent ID: `404`.
- `workspace_tip-search` without `query`: `400`.

## workspace-tip-antipatterns

- Do not delete and re-add a tip to edit it. That changes `id` and `created_at`. Use `workspace_tip-update` to keep identity and re-index.
- Do not use `workspace_tip` for structured problem-and-solution knowledge. Use `workspace_kb-add`.
- Always set `category` during bulk load. Uncategorized tips are harder to filter.
- Do not call `workspace_tip-session-load` with `k` above `20`. Too many tips pollute LLM context.
- Do not use `workspace_tip` for temporary session notes. Use `context_note-add`.
