---
title: "rag-specialized — snippet, infra-topology, and context RAG tools in Ukar"
domain: tools
tags: [rag, snippet, infra, topology, context, reindex, ukar-data]
related_tools: [rag_snippet, rag_infra-topology-index, context_rag-reindex, context_rag-search]
search_phrases:
  - how to extract a snippet from a RAG document in Ukar
  - how to index infrastructure topology for semantic search
  - how to search session context RAG in Ukar
  - how to reindex session context RAG
  - difference between rag_snippet and rag_search in Ukar
  - how to get a document fragment by ID in RAG
---

## rag-specialized

These specialized RAG tools handle tasks beyond generic CRUD. `rag_snippet` returns part of an indexed document by ID with no semantic search. Use it when you know the ID and need one slice. `rag_infra-topology-index` reindexes the infrastructure topology graph (domains, services, dependencies) into RAG. Run it after manifest or domain changes. `context_rag-reindex` reindexes context data for one session (`context_note`, `context_todo`, `context_checkpoint`). `context_rag-search` runs semantic search over active session context data, not Oracle guides.

## rag-specialized-parameters

`rag_snippet` requires `workspaceId` and `id`. It accepts optional character `offset` and `length` (default: full content). `rag_infra-topology-index` requires `workspaceId`. It accepts an optional `domain` to reindex one domain (default: all domains). `context_rag-reindex` requires `workspaceId` and `sessionId`. `context_rag-search` requires `workspaceId` and `query`. It accepts optional `sessionId` (default: active session) and optional `limit` (default 5).

## rag-specialized-example

```text
# Extract a document slice by ID
rag_snippet workspaceId="UKAR" id="decision-2026-07-11-rbac" offset=0 length=200
# Returns: first 200 characters of the document without semantic search

# Reindex infrastructure topology after a manifest change
rag_infra-topology-index workspaceId="UKAR"
# Returns: {indexed_domains: 4, indexed_services: 12, chunks_created: 16}

# Reindex one domain only
rag_infra-topology-index workspaceId="UKAR" domain="ukar-core"

# Reindex session context after many notes
context_rag-reindex workspaceId="UKAR" sessionId="fd3c82a7-c012-4c95-b6b9-54d55e1e7b2f"

# Search session context
context_rag-search workspaceId="UKAR" query="RBAC decisions made in this session"
# Returns: [{content:"Use granular roles...", score:0.88, source:"context_note"}, ...]
```

## rag-specialized-errors

`rag_snippet` with a missing `id` returns 404. `rag_snippet` with `offset` past the document length returns 422 with `offset out of bounds`. `rag_infra-topology-index` without a saved manifest returns 404 with `no manifests found for workspace`. `context_rag-reindex` with an invalid `sessionId` returns 404. `context_rag-search` with no indexed context documents returns an empty list, not an error.

## rag-specialized-antipatterns

Do not use `rag_snippet` for content discovery. Use `rag_search` when you do not know the ID. Use `rag_snippet` only after you have an ID from a search. Do not run `rag_infra-topology-index` on every deploy. Run it only when domain or service topology changes, to save embedding budget. Do not replace `context_search` with `context_rag-search` for exact text matches. `context_search` is faster for exact lookups. Run `context_rag-reindex` at the start of long sessions because the index becomes stale between sessions.
