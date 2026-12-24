---
title: "domainmap-rag-index - index workspace code in the semantic search corpus"
domain: tools
tags: [domainmap, rag-index, rag-search, corpus, embeddings, orphan-scopes, stale-documents, doc-revision, cleanup, ukar-code]
related_tools: [domainmap_rag-index, domainmap_rag-index-status, domainmap_rag-search, domainmap_prune-orphan-scopes, domainmap_purge-ghost-vectors, domainmap_analyze-async]
search_phrases:
  - why rag-index takes so long or indexes deleted worktree code
  - domainmap rag-index skipped_orphan deleted_stale more_stale
  - rag-search still returns code from a deleted worktree
  - huge entity document with thousands of callers in rag-index
  - oversized calls called_by tags on corpus chunks
  - what doc_rev means on domain map chunks
---

## domainmap-rag-index

`domainmap_rag-index` (`POST /tools/domainmap.rag-index`) writes one document per workspace entity into the `domainmap_rag-search` corpus.
It returns HTTP 202 with a job ID that you track with `domainmap_rag-index-status`.

Each document contains:
- The entity header (kind, name, FQN, file, line). The indexer never truncates the header.
- Deduplicated, byte-sorted ` calls: ` and ` called_by: ` lists.
  The same graph always yields identical bytes and the same `doc_rev`.
  `doc_rev` supports cleanup only; `rag-index` still re-embeds all chunks on every run without skipping unchanged entities.

The document text caps at 2,048 runes (at most four 512-rune chunks).
When both lists exceed the budget, a list shorter than half stays intact and the other takes the remainder.
Otherwise each list gets half. Truncation cuts on a name boundary and appends `(+N more)` for the omitted count.
Each chunk copies the `calls` and `called_by` tags, capped at 1,024 characters with the same `(+N more)` marker.
Before this cap, tags reached 110,177 characters and one entity with 17,004 callers generated about 3 MB of text.
Every run stamps chunks with `doc_rev`, a short hash of the document text.

The indexer skips entities whose file belongs only to a deletable orphan layer.
It shares the exact freshness rule of `domainmap_prune-orphan-scopes`:
blocked layers and live symbols pointing to newer worktrees stay indexed.

After all batches finish writing, cleanup runs automatically (including post-commit hook runs).
Cleanup deletes two chunk sets:
- Chunks for entities that no longer exist.
- Stale-revision chunks for indexed entities (shrunk document tails and legacy chunks without `doc_rev`).

Cleanup touches only `domain_map` chunks for that workspace.
In the live database, all 1,344,078 chunks use ID `<entity_id>#<index>`, and only `rag-index` writes them.

## domainmap-rag-index-parameters

- `domainmap_rag-index`:
  - `workspace_id` (required).
  - `force` (optional): Bypasses only the 1-hour cooldown, never the running-job guard.
  - Returns HTTP 202 `{workspace_id, job_id, total_entities, status}`. `total_entities` counts entities before orphan skipping.
- `domainmap_rag-index-status`:
  - `job_id` or `workspace_id`.
  - Returns `{job_id, workspace_id, status, indexed_count, total, skipped_orphan, deleted_stale, more_stale?, started_at, finished_at?, error?}`.
  - Once the run starts, `total` counts only entities queued for indexing.
  - `skipped_orphan` counts skipped orphan entities.
  - `deleted_stale` counts chunks deleted during cleanup.
  - `more_stale:true` indicates that stale deletion hit the 200,000-chunk cap per run; run again to finish.
- Revision cleanup runs in SQL batches of 20,000 entities, never one query per entity.
- This run does not delete already-indexed documents for skipped entities.
  Run `domainmap_prune-orphan-scopes apply=true` to delete the orphan layer, its entities, and their documents.

## domainmap-rag-index-example

```
# 1. Reindex (202) and poll
domainmap_rag-index workspace_id="acme-api"
# -> {job_id:"...", total_entities:232777, status:"started"}
domainmap_rag-index-status workspace_id="acme-api"
# -> {status:"done", indexed_count:19000, total:19000, skipped_orphan:213777, deleted_stale:41000, more_stale:false, ...}   (illustrative values)

# 2. High skipped_orphan: prune residue (preview first) and reindex
domainmap_prune-orphan-scopes workspace_id="acme-api"
domainmap_prune-orphan-scopes workspace_id="acme-api" apply=true

# 3. more_stale:true - repeat until 0 (use force=true if inside the 1-hour cooldown)
domainmap_rag-index workspace_id="acme-api" force=true
```

## domainmap-rag-index-errors

- Missing `workspace_id`: HTTP 400.
- Active 1-hour cooldown without `force`: HTTP 429 `REINDEX_RATE_LIMITED`.
  The cooldown starts only after the entire run, including cleanup, succeeds.
- Failed job with `error` prefix `domainmap rag-index: index batch [a:b]`:
  The embedder or database failed on that batch. Earlier batches stay saved, cleanup does not run, and the next call runs immediately.
- Failed job with `...indexed N entities but the stale-document cleanup failed...`:
  Indexing finished, and only cleanup failed. Run again; upsert is idempotent.
  Because cooldown stays clear, repeated cleanup failures cause every post-commit trigger to re-embed the whole workspace. Treat them as an incident.
- Failed job with `domainmap rag-index: orphan files: ...`:
  The indexer could not determine which entities to skip, so it refuses to index blindly. Possible causes:
  - `orphan-scope service is not fully wired`: `ukar-core` wiring error.
  - `not found`: The workspace has no registry entry.
  - `no registered root and no directory`: The workspace has neither a directory nor a registered root, so every entity would look orphaned.

## domainmap-rag-index-antipatterns

- Never treat a high `skipped_orphan` count as an error or try to fix it by reindexing.
  It reflects worktree and deleted-root residue still in the graph (for example under `.ukar`).
  Run `domainmap_prune-orphan-scopes` to delete the layers, entities, and documents.
- Never use `force=true` routinely. Use it only after fixing the indexing pipeline or when continuing cleanup after `more_stale:true`.
- Do not expect `rag-index` to delete entity vectors (`emb:<workspace>:<fqn>`) that `domainmap_query` uses.
  It cleans only search corpus chunks (`<fqn>#<n>`). Use `domainmap_purge-ghost-vectors` for entity vectors.
- Do not query or delete rows from `embeddings` with raw SQL. Vault, kb, and tip share that table.
- Reindex only to pick up new code. `domainmap_rag-search` already filters by workspace inside the query (see `domainmap-query`).
