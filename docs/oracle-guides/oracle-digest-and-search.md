title: "oracle.digest-generate, oracle.digest-backfill, and oracle.search-tools — Oracle digest and tool discovery"
namespace: oracle
domain: tools
tags: [oracle, digest, backfill, search-tools, discovery]
related_tools: [oracle.digest-generate, oracle.digest-backfill, oracle.search-tools, rag.oracle-search]
search_phrases:
  - "How do I generate or backfill oracle tool digests"
  - "oracle.search-tools find matching Ukar tools without loading all schemas"
  - "Batch update Oracle usage digests for newly added MCP tools"

## oracle-digest-and-search
### oracle-search-tools
**oracle.search-tools** searches registered Ukar tools with natural-language intent. It returns matching tool names and short descriptions. It does not load every JSON schema into context.

### oracle-digest-generate
**oracle.digest-generate** creates a compact usage digest for one tool or cluster. It reads the live schema and guide documents.

### oracle-digest-backfill
**oracle.digest-backfill** creates missing digests for all registered tools in batch. This keeps Oracle summaries current after new tool releases.

## oracle-digest-and-search-parameters
- `query` (string, for `oracle.search-tools`): Natural-language intent.
- `tool_name` (string, optional for `oracle.digest-generate`): Target tool.

## oracle-digest-and-search-example
```json
{ "query": "find ontology drift edges" }
```

## oracle-digest-and-search-errors
- `400`: Empty query or missing required identifier.

## oracle-digest-and-search-antipatterns
- Do not load all raw MCP schemas into context. Run `oracle.search-tools` first.
