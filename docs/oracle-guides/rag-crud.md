---
title: "rag-crud — index, search, update, and delete RAG documents in Ukar"
domain: tools
tags: [rag, index, search, delete, update, embeddings, ukar-data]
related_tools: [rag_search, rag_index, rag_delete, rag_update]
search_phrases:
  - how to index a document in Ukar RAG
  - how to run semantic similarity search in Ukar RAG
  - how to delete a document from the RAG index
  - how to update an indexed document in RAG
  - difference between rag_search and rag_oracle-search in Ukar
  - how to run vector document search in Ukar
---

## rag-crud

These tools provide CRUD operations for the generic Ukar RAG index. Use them for arbitrary content. The oracle RAG stores only guides, and the vault RAG indexes the Obsidian vault. `rag_index` indexes a document with an explicit ID. It creates a new entry or replaces an existing entry. `rag_search` runs a semantic similarity search and returns ranked documents with scores. `rag_update` updates the content, the metadata, or both for an indexed document and re-embeds the text. `rag_delete` deletes a document by ID.

## rag-crud-parameters

`rag_index` requires `workspaceId`, `id` (unique document string), and `content` (text to embed). It accepts an optional `metadata` object of key-value pairs for filters, such as `{"type":"decision","card":"CD-1089"}`. `rag_search` requires `workspaceId` and `query`. It accepts optional `limit` (default 5) and optional `filter` (metadata object, such as `{"type":"decision"}`). `rag_update` requires `workspaceId` and `id`. Provide at least one of `content` or `metadata`. `rag_delete` requires `workspaceId` and `id`.

## rag-crud-example

```text
# Index a technical decision
rag_index workspaceId="UKAR" id="decision-2026-07-11-rbac" content="Use granular roles instead of primitive roles for all agents. Reason: least privilege and prompt injection mitigation." metadata={"type":"decision","date":"2026-07-11","card":"CD-1088"}

# Run semantic similarity search
rag_search workspaceId="UKAR" query="agent access policy in Ukar" limit=3
# Returns: [{id:"decision-2026-07-11-rbac", score:0.91, content:"..."}, ...]

# Search with a metadata filter
rag_search workspaceId="UKAR" query="agent roles" filter={"type":"decision"}

# Update a document
rag_update workspaceId="UKAR" id="decision-2026-07-11-rbac" content="Updated: use granular roles plus an explicit deny list for destructive operations." metadata={"type":"decision","updated":"2026-07-12"}

# Delete an obsolete document
rag_delete workspaceId="UKAR" id="decision-2025-01-01-legacy"
```

## rag-crud-errors

`rag_index` with empty `content` returns 400. `rag_search` with empty `query` returns 400. `rag_search` on an empty index returns an empty list, not an error. `rag_update` with a missing `id` returns 404. `rag_delete` with a missing `id` returns 404. If the embedding model fails (Ollama offline), `rag_index` and `rag_update` return 503 with `embedding model unavailable`.

## rag-crud-antipatterns

Do not use `rag_search` for Oracle guides. Use `rag_oracle-search`, which targets `docs/oracle-guides/` with optimized chunks. Always include `metadata.type` when you index content. Missing metadata prevents precise filters in future searches. Do not use random UUIDs for `rag_index`. Fixed IDs let `rag_update` replace content without duplicates. Remember that `rag_update` re-embeds the full document. For large documents, split sections under separate IDs.
