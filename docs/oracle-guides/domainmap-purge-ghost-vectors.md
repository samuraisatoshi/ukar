---
title: "domainmap-purge-ghost-vectors - delete ghost vectors from the domain map"
domain: tools
tags: [domainmap, purge, ghost-vectors, embeddings, orphan-embeddings, semantic-search, cleanup, reset, ukar-code]
related_tools: [domainmap_purge-ghost-vectors, domainmap_reset, domainmap_prune-orphan-scopes, domainmap_query, domainmap_rag-search, domainmap_rag-index]
search_phrases:
  - domainmap_query returns fewer results than requested k
  - how to delete orphan embeddings from the domain map
  - semantic code search still recalls deleted entities
  - ghost vectors in the domain map after reset or prune
  - how to clean the embeddings table without deleting vault and kb
  - domainmap purge ghost vectors preview apply
---

## domainmap-purge-ghost-vectors

`domainmap_purge-ghost-vectors` deletes ghost vectors from the domain map.
A ghost vector belongs to an entity that no longer exists in the workspace.

The purge handles two vector populations:
1. Entity vectors: ID format `emb:<workspace>:<fqn>`, namespace `code`, linked by `embedding_id`. `domainmap_query` searches these.
2. Search corpus chunks: ID format `<fqn>#<n>`, tagged `domain_map`, stored in a global partition with workspace in metadata. `domainmap_rag-search` searches these.

Ghosts accumulate when re-analysis, deleted files, worktrees, or resets leave old embeddings behind.
In Ukar, 86,706 of 101,814 entity vectors (85%) and 9,954 corpus chunks became ghosts.
Because `domainmap_query` takes the top-k nearest vectors before discarding missing entities, k=10 often returned only 1 to 5 hits.

The purge identifies a ghost vector with these rules:
- Entity vector: It starts with `emb:<workspace>:`, no entity references it, and no entity name matches its ID suffix.
  The suffix guard protects vectors for entities that still await linking.
- Corpus chunk: It carries tag `domain_map`, belongs to the workspace, and no entity matches metadata `entity_id`.

The purge never touches vault, kb, tip, untagged vectors, or vectors from other workspaces.
Both `domainmap_reset` (full and scoped) and `domainmap_prune-orphan-scopes` already call this purge after entity deletion.
Call this tool directly to clean pre-existing residue.

## domainmap-purge-ghost-vectors-parameters

- `workspace_id` (required).
- `apply` (optional boolean):
  - Omitted or `false` runs a preview (counts only, deletes nothing).
  - `true` deletes ghost vectors.
- Response: `{workspace_id, applied, entity_vectors, corpus_vectors, total, more, note}`.
- `apply=true` re-evaluates rules at runtime instead of replaying a preview list.
  Any entity that appears between preview and apply keeps its vector.
- The tool collects ghost IDs once and deletes by primary key in batches of 2,000.
- It runs detached from the client with a 15-minute server timeout and is idempotent.
- Each call caps at 200,000 vectors per population. `more:true` means you hit the cap; call again to continue.
- Fast deletion relies on index `dm_entities_embedding_id_idx` (migration 0149).
  Without that index, each delete scans `dm_entities` (13.8 s for 9,000 deletes beside 30,000 entities, versus 88 ms with the index).

## domainmap-purge-ghost-vectors-example

```
# 1. Preview (default): counts only
domainmap_purge-ghost-vectors workspace_id="UKAR"
# -> {applied:false, entity_vectors:86706, corpus_vectors:9954, total:96660, more:false, note:"Preview only..."}

# 2. Apply (only after reading the preview)
domainmap_purge-ghost-vectors workspace_id="UKAR" apply=true
# -> {applied:true, entity_vectors:86706, corpus_vectors:9954, total:96660, more:false, note:"Removed..."}

# 3. Repeat deletes nothing; if more:true, repeat until total hits 0
domainmap_purge-ghost-vectors workspace_id="UKAR" apply=true   # -> total:0

# 4. Verify result: k=10 now returns 10 when 10 entities match
domainmap_query workspace_id="UKAR" query="domain map reset" k=10
```

## domainmap-purge-ghost-vectors-errors

- Missing `workspace_id`: HTTP 400 `workspace_id is required`.
- Unknown workspace: HTTP 404 `workspace not found`.
- Unwired purge service in `ukar-core`: HTTP 500 `ghost-vector purge is unavailable`.
- Any other failure: HTTP 500 `ghost-vector purge failed after removing N vectors; calling again continues`.
  Details stay only in the `ukar-core` log. Already-deleted vectors stay gone, and repeating finishes the job safely.
- `more:true` is not an error.
- When this purge fails inside `domainmap_reset` or `domainmap_prune-orphan-scopes`, those tools return HTTP 200 with `purge_failed:true`.
  Follow their message and call this tool with `apply=true`.

## domainmap-purge-ghost-vectors-antipatterns

- Never run `apply=true` without reading the preview first.
  Investigate any unexpectedly large total, or a zero total right after an analysis deletes files.
- Never run raw SQL `DELETE` against the `embeddings` table.
  Vault, kb, tip, and code across all workspaces share that table.
  Deleting rows "unreferenced by entities" wipes vault, kb, and tip vectors for the workspace.
- Do not confuse this purge with workspace filtering in `domainmap_rag-search` (CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER; see `domainmap-query`).
  Filtering lets small workspaces find their own code; purging deletes vectors for vanished entities.
- Do not confuse this purge with `domainmap_rag-index`.
  `domainmap_rag-index` deletes stale corpus chunks (`<fqn>#<n>`), but never deletes entity vectors (`emb:<workspace>:<fqn>`) that `domainmap_query` needs.
- Do not schedule this purge as a blind cron job.
  Although it runs safely alongside analysis, returning ghosts point to an entity deletion path that skips purging. Find that root cause.
