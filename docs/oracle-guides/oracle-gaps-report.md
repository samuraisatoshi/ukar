title: "oracle-gaps-report - prioritized queue of documentation gaps from oracle-search miss clusters"
namespace: oracle
domain: tools
tags: [oracle, telemetry, miss, gaps, clustering, embedding, coverage, learning-loop]
related_tools: [oracle.gaps-report, rag.oracle-search, oracle.coverage-audit, oracle.reindex]
search_phrases:
  - how to find what the oracle cannot answer
  - which questions the oracle answers poorly or misses often
  - prioritized queue of oracle documentation gaps
  - oracle gaps report clusters of misses grouped by similarity
  - where oracle searches with low scores go
  - next guide to write from real user misses
  - difference between oracle.coverage-audit and oracle.gaps-report

## oracle-gaps-report

`oracle.gaps-report` closes the oracle learning loop (EP-106 Wave 1). It groups real search misses so you know which guide to write or update next.

The `rag.oracle-search` handler writes each miss to `oracle_misses`. A miss is a query with no results or a best score below `UKAR_ORACLE_MISS_THRESHOLD` (default `0.45`). The write runs asynchronously as best-effort. It never blocks or fails the search call.

This tool reads `oracle_misses` and groups similar queries together. It uses `embeddinggemma` embeddings and cosine similarity (default threshold `0.85`). It runs single-pass clustering without centroid recomputation.

The response sorts clusters by frequency in descending order. The top cluster is the question that most often got a poor answer.

`oracle.gaps-report` complements `oracle.coverage-audit` (EP-106 Wave 0):
- `oracle.coverage-audit` measures structural gaps (tools with no guide pointing to them).
- `oracle.gaps-report` measures real usage gaps (guides that exist but fail to answer actual questions).

## oracle-gaps-report-parameters

`POST /tools/oracle.gaps-report` takes no input parameters. Send an empty JSON body `{}`.

The response schema is:
- `total_misses`: number of rows in `oracle_misses`.
- `total_clusters`: number of clusters.
- `clusters`: array sorted by `count` descending.

Each cluster object contains:
- `representative_query`: first query seen in the cluster, not a recalculated centroid.
- `queries`: all query strings in the cluster.
- `count`: number of misses in the cluster.
- `avg_best_score`: average best search score across the cluster.

Read all items in `queries[]` when you design a new guide. Do not rely only on `representative_query`.

## oracle-gaps-report-example

```bash
curl -X POST http://127.0.0.1:6583/tools/oracle.gaps-report -d '{}'
# -> {
#   "total_misses": 214,
#   "total_clusters": 37,
#   "clusters": [
#     {
#       "representative_query": "how to track vault reindex",
#       "queries": [
#         "how to track vault reindex",
#         "vault reindex status",
#         "vault reindex stuck"
#       ],
#       "count": 9,
#       "avg_best_score": 0.28
#     }
#   ]
# }
# The top cluster (count=9, low avg_best_score) is a priority candidate.
# Write a new guide or update related_tools and search_phrases in the closest guide (see vault-reindex.md).
```

## oracle-gaps-report-errors

- Postgres unavailable when listing `oracle_misses`: returns `500` with the driver error message.
- Ollama or `embeddinggemma` unavailable during batch embedding: returns `500` with `"oraclemiss: embed miss queries: ..."`. The full request fails with no clusters and no partial fallback.
- Empty `oracle_misses` table (new telemetry or threshold never hit): returns `200` with `total_misses: 0`, `total_clusters: 0`, and `clusters: []`. This is not an error.

## oracle-gaps-report-antipatterns

- Do not poll `oracle.gaps-report` in a tight loop. Misses accumulate over days or weeks of real `rag.oracle-search` usage, not minutes.
- Do not treat `avg_best_score` as a structural coverage metric. Use `oracle.coverage-audit` to check if a tool has any guide. `oracle.gaps-report` only sees tools that users already searched.
- Do not act on low-count clusters (`1` or `2`) without reading all `queries[]`. A single bad query from one agent can create noise. Prioritize clusters with high `count` and consistently low `avg_best_score`.
- Do not write a new guide from `representative_query` alone. That string is only the first query seen. Read all `queries[]` to cover the real phrasing variations.
