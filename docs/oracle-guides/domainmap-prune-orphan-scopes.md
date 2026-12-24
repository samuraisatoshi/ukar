---
title: "domainmap-prune-orphan-scopes - delete domain map layers for unregistered roots"
domain: tools
tags: [domainmap, prune, orphan-scope, scope-key, residue, cleanup, roots-remove, ukar-code]
related_tools: [domainmap_prune-orphan-scopes, domainmap_roots-list, domainmap_roots-add, domainmap_roots-remove, domainmap_analyze-all, domainmap_reset, domainmap_entity-list]
search_phrases:
  - how to clean domain map residue from roots that no longer exist
  - domain map with hundreds of thousands of entities from old worktrees
  - how to delete orphan scope_key layers from domainmap
  - domainmap prune orphan scopes preview apply
  - entities from deleted roots still appear in search and counts
  - how to delete only residue without resetting the whole workspace
---

## domainmap-prune-orphan-scopes

`domainmap_prune-orphan-scopes` deletes stale domain map layers from the database.
Each `(root, language, mode)` analysis creates a `dm_scope_state` row with its latest file list.
When you delete or abandon a root, its layer and entities stay and inflate counts, search, and RAG.
In a large workspace, stale worktree layers can hold far more entities than the active codebase.

A layer becomes an orphan when its root matches neither a registered root nor `Workspace.Directory`.
Comparison checks both the raw path and symlink-resolved path, ignoring letter case.
Therefore, a symlink or casing difference never turns a live root into an orphan.
The tool never judges the legacy empty `scope_key` layer.
The `Workspace.Directory` layer always survives, with or without registered roots.
Only the root determines orphan status; language and mode do not count.

Entities do not store their layer key (their primary key is workspace plus FQN).
So deletion works by file and uses a freshness guard:
- It deletes entities whose file belongs only to orphan layers (files in any live layer stay).
- It deletes relations whose source entity disappears, plus the orphan layer rows.
- It deletes an orphan layer only when every live layer finishes analysis after the orphan layer.

This guard matters for worktrees of the same repository that emit identical FQNs (for example Go `ukar-core/internal/...`).
Current TS/JS extraction puts absolute paths in FQNs, so those do not collide.
If a worktree analysis runs after the live analysis, the live symbol row points to the worktree file.
Deleting that row removes the live symbol until the next analysis.
Therefore, such layers stay in `blocked` until you re-analyze.

The tool never touches disk files or other workspaces.
Layer deletion runs in one all-or-nothing transaction.
When `apply=true`, the tool ends by purging ghost vectors (see `domainmap-purge-ghost-vectors`).

## domainmap-prune-orphan-scopes-parameters

- `workspace_id` (required).
- `apply` (optional boolean):
  - Omitted or `false` runs a preview. It executes the same SQL statements and rolls them back.
  - `true` commits the deletion.
- Response: `{workspace_id, applied, layers:[{root, language, mode, files, entities, relations}], blocked:[{root, language, mode, reanalyze:[{root, language, mode}]}], totals:{layers, blocked, files, entities, relations}, note, vectors?, purge_failed?}`.
- `layers` and `blocked` sort by `(root, language, mode)`.
- `vectors` appears only when `apply=true` deletes layers. It contains `{entity_vectors, corpus_vectors, total, more}`.
- `purge_failed:true` indicates that only the ghost-vector purge fails after commit.
- If two orphan layers share a file (same root, two modes), the first layer in key order counts that file once.
- `blocked` lists orphan layers that stay because at least one live layer has an older or equal analysis timestamp.
  `reanalyze` names the exact live layers to re-analyze first.
- The operation is idempotent: a repeat `apply=true` returns `layers:[]`, while blocked layers stay blocked until re-analysis.
- Preview captures a snapshot, not a lock. If roots or analyses change before `apply`, `apply` recalculates and its report wins.
- Deletion runs in batches of 2,000 files inside the transaction with a 10-second `lock_timeout`.

## domainmap-prune-orphan-scopes-example

```
# 0. Re-analyze registered roots first so orphan layers older than live layers unblock
domainmap_analyze-all-async workspace_id="acme-api"      # poll with domainmap_analyze-all-status

# 1. Preview (default): deletes nothing
domainmap_prune-orphan-scopes workspace_id="acme-api"
# -> {applied:false, layers:[{root:"/repo/.ukar/worktrees/CD-X", language:"", mode:"syntax",
#     files:812, entities:9400, relations:31000}, ...], blocked:[], totals:{layers:73, blocked:0, ...}, note:"Preview only..."}
# If blocked lists [{root:"/repo/.ukar/worktrees/CD-Y", reanalyze:[{root:"/repo/mobile", language:"kotlin", mode:"syntax"}]}],
# re-analyze that root (domainmap_analyze root=/repo/mobile language=kotlin) and repeat preview.

# 2. Check which roots must survive; register missing ones and repeat preview
domainmap_roots-list workspace_id="acme-api"

# 3. Apply
domainmap_prune-orphan-scopes workspace_id="acme-api" apply=true

# 4. Repeat deletes nothing
domainmap_prune-orphan-scopes workspace_id="acme-api" apply=true   # -> layers:[]
```

## domainmap-prune-orphan-scopes-errors

- Missing `workspace_id`: HTTP 400 `workspace_id is required`.
- Unknown workspace: HTTP 404 `workspace not found`.
- Concurrent analysis write on the same workspace (deadlock, serialization conflict, or 10-second `lock_timeout`):
  HTTP 409 with `Retry-After: 10`. Nothing disappears; retry shortly.
- Unwired root registry or workspace repository in `ukar-core`: HTTP 500 `orphan-scope pruning is unavailable`.
- Any other failure: HTTP 500 `orphan-scope prune failed`. Details stay only in the `ukar-core` log.
- On error during layer deletion, the transaction rolls back with no partial deletion.
- Blocked layers are not errors. HTTP 200 returns `blocked` and `note` explaining what to re-analyze.
- Vector purge failure after commit is not an error. HTTP 200 returns `purge_failed:true` and tells you to run `domainmap_purge-ghost-vectors apply=true`.
  HTTP 200 avoids inviting blind retries of a destructive call.
- `apply=true` runs detached from the client connection with a 15-minute server timeout.
  If an MCP client times out around 120 seconds on a large workspace, the server finishes the run. A repeat call returns `layers:[]`.

## domainmap-prune-orphan-scopes-antipatterns

- Never run `apply=true` without reading the preview first.
  If the preview lists a layer that must survive, register its root with `domainmap_roots-add` and repeat the preview.
- Do not ignore `blocked`. Forcing deletion deletes live symbols whose rows still point to a newer worktree analysis.
  Re-analyze the roots in `reanalyze` with `domainmap_analyze-all-async`.
- Do not use full `domainmap_reset` (no selector) to clean residue. It deletes every entity in the workspace, including live ones.
  Use scoped `domainmap_reset` with a selector to rebuild a registered root.
- Do not ignore `purge_failed:true`. Ghost vectors remain in semantic search until you run `domainmap_purge-ghost-vectors apply=true`.
- Do not confuse pruning with prevention. `confineRoot` already blocks registering roots inside ignored folders such as `.ukar` or `node_modules`.
  Pruning cleans only historical residue, and incoming relations from live entities to deleted entities remain unchanged.
