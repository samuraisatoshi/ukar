title: "knowledge.search and context.pack — Federated knowledge retrieval and budgeted context packing"
namespace: oracle
domain: tools
tags: [knowledge, search, context-pack, graphrag, budget, ontology]
related_tools: [knowledge.search, context.pack, domainmap.rag-search, workspace.kb-search]
search_phrases:
  - "How do I search federated knowledge across code ontology vault and KB"
  - "knowledge.search hybrid GraphRAG query"
  - "context.pack token budget context brief for a card"

## knowledge-and-context-pack
### knowledge-search
**knowledge.search** runs federated hybrid search inside one `workspace_id`. It searches DomainMap entities, ontology nodes, vault documents, and published KB entries. Use it to get cross-layer context for an objective, rule, or bug.

### context-pack
**context.pack** builds a token-budgeted context bundle for a workspace and query or card. The bundle contains entities, ontology lineage, decisions, and KB entries. The tool ranks items and removes low-priority items to prevent context overflow.

## knowledge-and-context-pack-parameters
- `workspace_id` (required): Target workspace identifier.
- `query` (required): Natural-language search intent.
- `k` / `max_tokens` (optional): Result limit or strict token budget.

## knowledge-and-context-pack-example
```json
{ "workspace_id": "ukar-mcp-go", "query": "cross-vendor antagonist", "max_tokens": 1200 }
```

## knowledge-and-context-pack-errors
- `400`: Empty `workspace_id` or `query`.

## knowledge-and-context-pack-antipatterns
- Do not skip `context.pack` and paste unbounded raw files into the prompt context.
