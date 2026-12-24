---
title: "domainmap-lifecycle - domain map reset and snapshots in Ukar"
domain: tools
tags: [domainmap, reset, snapshot, federate, lifecycle, workspace, ukar-code]
related_tools: [domainmap_reset, domainmap_snapshot, domainmap_federate, domainmap_prune-orphan-scopes, domainmap_purge-ghost-vectors]
search_phrases:
  - how to reset the domain map of a workspace in Ukar
  - how to reset one domain map root without deleting the whole workspace
  - domainmap_reset deletes everything without confirmation
  - domainmap_snapshot is read-only and returns the latest snapshot
  - domainmap_federate always returns 501 not implemented
  - domainmap reset snapshot federate lifecycle workspace
---

## domainmap-lifecycle

`domainmap_reset workspace_id="W"` has two modes: full reset and scoped reset.
- Without a selector, it immediately deletes all domain map entities and relations for the workspace.
  It is idempotent and has no confirmation flag.
  Then it purges ghost vectors (embeddings for deleted entities).
  It never touches vault, kb, tip, or other workspaces.
- With a selector (`root` or `root_name`, plus optional `language` and `mode`), it resets only layers of that root.
  `root` is the path of a registered root or the workspace directory. `root_name` is a registered name.
  It uses the same engine and freshness guard as `domainmap_prune-orphan-scopes`.
  It runs in preview mode until you pass `apply=true`.
  Any selector key (even empty) or `apply` makes the call scoped and requires `root` or `root_name`.
  Otherwise the call returns HTTP 400, so a stray key never triggers a full reset.
  Because of the freshness guard, right after `domainmap_analyze-all` only the first-analyzed root is usually ready to reset.
  Other roots show `blocked` because an older root survives. Re-analyze the listed roots first.

`domainmap_snapshot workspace_id="W"` is read-only.
It returns the latest existing snapshot for the workspace and never creates a new snapshot.
`domainmap.analyze` and `domainmap.entity-enrich` create snapshots automatically inside the extraction transaction.

`domainmap_federate workspace_id="W"` is not implemented.
It always returns HTTP 501. A code comment marks it `"(future)"`.

## domainmap-lifecycle-parameters

- `domainmap_reset`:
  - `workspace_id` (required).
  - Selector (optional): `root` or `root_name`, never both.
  - `language` and `mode` (`syntax` or `type_check`) restrict the scope. `root_name` inherits its registered language, like analyze.
  - `apply` (boolean) applies only to scoped reset (omitted means preview).
  - Sending `apply`, `language`, or `mode` without `root` or `root_name` returns HTTP 400, never a full reset.
  - Full reset response: `{reset:true, vectors:{entity_vectors, corpus_vectors, total, more}, purge_failed?, note?}`.
  - Scoped reset response (same shape as prune): `{workspace_id, applied, layers, blocked, totals, note, vectors?, purge_failed?}`.
  - `purge_failed:true` means the server committed the deletion, but vector purge failed (HTTP 200). Run `domainmap_purge-ghost-vectors apply=true` to finish.
- `domainmap_snapshot`:
  - `workspace_id` (required). No `label` or `description` parameters exist.
  - Returns the latest `Snapshot`: `{id, workspace_id, entity_count, relation_count, count_only, created_at}`.
- `domainmap_federate`:
  - Accepts `workspace_id`, `root`, `mode`, and `language`.
  - Always returns HTTP 501 `"federate not supported"`. Parameters have no effect.

## domainmap-lifecycle-example

```
# Read the latest snapshot (does not create a new snapshot)
domainmap_snapshot workspace_id="UKAR"
# Returns: {id:"a1b2c3d4-...", workspace_id:"UKAR", entity_count:342, relation_count:891, count_only:false, created_at:"2026-08-13T14:50:00Z"}
# Save the returned "id" as baseline_id for domainmap_baseline-report (see domainmap-governance.md)

# Full reset (no confirmation - irreversible, use with care)
domainmap_reset workspace_id="UKAR"
# Returns: {reset:true, vectors:{entity_vectors:86706, corpus_vectors:9954, total:96660, more:false}}
# After reset: run domainmap_analyze-async to repopulate and create a new snapshot

# Reset one registered root (preview by default; only layers of that root)
domainmap_reset workspace_id="acme-api" root_name="mobile"
# Returns prune shape: {applied:false, layers:[...], blocked:[...], totals:{...}, note:"Preview only..."}
# After you review the preview and blocked is empty:
domainmap_reset workspace_id="acme-api" root_name="mobile" apply=true

# Federation (not implemented - always 501)
domainmap_federate workspace_id="UKAR"
# Returns: 501 "federate not supported"
```

## domainmap-lifecycle-errors

- Invalid selector on `domainmap_reset` (missing `root` and `root_name`, both set, or `mode` outside `syntax`/`type_check`): HTTP 400.
- Unknown `root_name`, or `root` that matches no registered root or workspace directory: HTTP 404.
  Use `domainmap_prune-orphan-scopes` to delete unregistered roots.
- Concurrent analysis write on the same workspace: HTTP 409 with `Retry-After: 10`. The server deletes nothing.
- `purge_failed:true` is not an error. The server committed the deletion and returned HTTP 200. Follow `note` and run `domainmap_purge-ghost-vectors apply=true`.
- Empty `workspace_id` on `domainmap_reset` or `domainmap_snapshot`: HTTP 400.
- `domainmap_snapshot` on a workspace with zero snapshots (never analyzed): Not-found error.
- `domainmap_federate`: Always returns HTTP 501 `"federate not supported"`, regardless of parameters.

## domainmap-lifecycle-antipatterns

- Do not call `domainmap_reset` expecting a confirmation flag. Without a selector, it deletes immediately.
- Never run a full reset before you inspect `domainmap_snapshot` to record what you lose. The operation is irreversible, and large repos take minutes to re-analyze.
- Do not use a full reset to clean residue or rebuild one root.
  Use `domainmap_prune-orphan-scopes` for unregistered roots, or scoped `domainmap_reset` for a registered root. Both preview by default.
- Do not ignore `blocked` or `purge_failed`.
  For `blocked`, re-analyze the listed roots with `domainmap_analyze-all-async`.
  For `purge_failed`, run `domainmap_purge-ghost-vectors apply=true`.
- Do not expect `domainmap_snapshot` to save a new snapshot. It reads only the latest snapshot from the last `analyze`.
- Do not use `domainmap_federate` to merge workspaces. For cross-workspace lookup, call `domainmap_query` or `domainmap_where-is` per workspace.
