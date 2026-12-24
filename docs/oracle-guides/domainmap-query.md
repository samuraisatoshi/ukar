---
title: "domainmap-query - query and search entities in the Ukar domain map"
domain: tools
tags: [domainmap, query, search, entity-list, implementors, where-is, rag, ukar-code]
related_tools: [domainmap_query, domainmap_rag-search, domainmap_entity-list, domainmap_implementors, domainmap_where-is]
search_phrases:
  - how to search code entities in the Ukar domain map
  - how to find where a struct or interface lives in the codebase
  - how to list all entities of a workspace in the domain map
  - how to find implementors of an interface in Ukar
  - difference between domainmap_query and domainmap_rag-search
  - how to run semantic code search with domainmap in Ukar
---

## domainmap-query

These tools query and search the `ukar-code` entity and relation graph.

- `domainmap_query workspace_id="W" query="<NL>"` embeds the query text and returns the top-k semantically similar code entities.
- `domainmap_rag-search workspace_id="W" query="<text>"` searches the domain map RAG namespace for code entities.
  It differs from `rag_search`, which searches generic docs.
  The query filters by workspace before applying the limit, so small workspaces receive their own top-k chunks.
  Up to 50,000 chunks in the workspace, search runs exact scan.
  Above 50,000 chunks, it uses the vector index with iterative scan. That scan is approximate and may return fewer than `k` hits (with a warning in `ukar-core.log`).
  The endpoint sanitizes queries (max 500 chars, strips control chars, rejects injection patterns with HTTP 422).
- `domainmap_entity-list workspace_id="W"` lists every entity in the workspace with no filter and a slim shape (`fqn`, `kind`, `name`).
- `domainmap_implementors workspace_id="W" interface_fqn="<FQN>"` returns all types that implement an interface.
  It requires `type_check` analysis (HTTP 409 if only `syntax` exists).
- `domainmap_where-is workspace_id="W" fqn="<FQN>"` returns the package, file, and line for an exact full FQN.

## domainmap-query-parameters

- `domainmap_query`:
  - `workspace_id` and `query` (required).
  - `k` (optional): Result count (not `limit`). No `entity_type` parameter exists.
- `domainmap_rag-search`:
  - `workspace_id` and `query` (required; 1 to 500 chars).
  - `k` (optional): Default 10, max 50 (not `limit`).
  - Returns `{workspace_id, query, results: [{entity_id, workspace_id, content, score}]}` sorted by descending score.
  - No matches returns `results: []`, not an error.
- `domainmap_entity-list`:
  - `workspace_id` (required). Parameters `entity_type`, `file_path`, and `limit` do not exist.
  - Returns slim shape (EP-056): `{count, items:[{fqn, kind, name}]}` without `file`, `line`, or `end_line`.
  - Use `domainmap_where-is` for location details of one FQN.
- `domainmap_implementors`:
  - `workspace_id` and `interface_fqn` (required; full interface FQN, not `entity`).
  - Example: `"ukar-core/internal/domain/kanban.CardRepository"`.
  - Returns HTTP 409 if the workspace has only `syntax` edges. Run `type_check` first (see `domainmap-entities.md`).
- `domainmap_where-is`:
  - `workspace_id` and `fqn` (required; full FQN, not short name or `entity`).
  - Returns the entity location (package, file, line).

## domainmap-query-example

```
# NL query - find entities related to card lifecycle
domainmap_query workspace_id="UKAR" query="card lifecycle state machine transitions" k=5

# Semantic RAG search - sprint planning code
domainmap_rag-search workspace_id="UKAR" query="sprint backlog planning replan"
# Returns: {workspace_id:"UKAR", query:"...", results:[{entity_id:"...", workspace_id:"...", content:"...", score:0.87}, ...]}

# List all workspace entities (slim - no filter, only workspace_id accepted)
domainmap_entity-list workspace_id="UKAR"
# Returns: {count: N, items: [{fqn:"...CardRepository", kind:"interface", name:"CardRepository"}, ...]}

# Find all implementors of CardRepository (requires prior type_check analysis)
domainmap_implementors workspace_id="UKAR" interface_fqn="ukar-core/internal/domain/kanban.CardRepository"

# Locate where SprintService lives, using full FQN
domainmap_where-is workspace_id="UKAR" fqn="ukar-core/internal/app/kanban.SprintService"
```

## domainmap-query-errors

- Empty `query` on `domainmap_query`: Error.
- Empty `query` on `domainmap_rag-search`: HTTP 400.
- `query` over 500 chars or matching an injection pattern on `domainmap_rag-search`: HTTP 422.
- Workspace above 50,000 chunks with `pgvector` older than 0.8.0 on `domainmap_rag-search`: HTTP 500.
  The `ukar-core` log records `pgvector is too old ... need 0.8.0 or newer`.
  Install a newer package and run `ALTER EXTENSION vector UPDATE`. Smaller workspaces do not need this upgrade.
- Unknown FQN on `domainmap_where-is`: HTTP 404.
- No type-check-verified `implements` edge for the interface on `domainmap_implementors`: HTTP 409 `ErrTypeCheckRequired`.
  Re-analyze only the root containing the interface and its implementations with `mode="type_check"`.
- Interface with zero implementors on `domainmap_implementors`: Empty list, not an error.
- Unanalyzed workspace on `domainmap_entity-list`: Empty list.

## domainmap-query-antipatterns

- Do not use `domainmap_entity-list` as a search tool. It has no filters and omits `file` and `line`.
  Use `domainmap_where-is` with a full FQN, or use `domainmap_query`/`domainmap_rag-search` for free text.
- Do not confuse `domainmap_rag-search` with `rag_search`.
  `domainmap_rag-search` searches code entities; `rag_search` searches generic docs such as oracle guides and vault.
- Do not treat `domainmap_rag-search` above 50,000 chunks as exact.
  It uses the approximate vector index and logs `corpus search returned fewer hits than asked` when short.
  In those workspaces, use a narrower query or `domainmap_query`.
- Do not assume `domainmap_implementors` requires `type_check` on the whole workspace.
  Gating applies per edge; other roots can stay in `syntax` mode (see `domainmap-multi-root-antipatterns`).
- Do not pass `entity` or `limit` to these tools. Use `interface_fqn`, `fqn`, and `k`.
  The schema silently ignores unknown field names without returning an error.
