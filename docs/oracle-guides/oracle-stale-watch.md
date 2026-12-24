title: "oracle-stale-watch - needs_review queue for guides that may be outdated after a tool handler commit"
namespace: oracle
domain: tools
tags: [oracle, stale, staleness, needs_review, guide-factory, review-queue, commit-hook]
related_tools: [oracle.stale-report, oracle.stale-resolve, oracle.coverage-audit, oracle.consult]
search_phrases:
  - oracle guide may be outdated after changing a handler
  - needs_review queue for oracle guides
  - how to mark a guide as reviewed again
  - what each field in oracle stale report means
  - what marks an oracle guide as needs_review automatically

## oracle-stale-watch

`oracle.stale-report` and `oracle.stale-resolve` (`CD-ORACLE-STALENESS-WATCH-T01/T02/T03`, EP-106 Wave 4) manage the `needs_review` queue for outdated oracle guides.

When a commit edits a Go tool handler (`mux.HandleFunc("METHOD /tools/<name>", ...)`), `StatusTracker.MarkNeedsReview` marks that tool. It also marks every tool that shares at least one guide with it. Expansion stops at exactly 1 level. If A and B share `guide-1`, and B and C share `guide-2`, marking A marks A and B, not C.

Marking runs automatically outside these tools:
- The git hook `scripts/hooks/post-commit.sh` lists changed files.
- It runs `go run ./scripts/oracle-stale-mark --files <a.go,b.go> --commit <sha>`.
- That program extracts tool names using the same `HandleFunc("METHOD /tools/<name>"` regex as `guidefactory.GroundingCollector`. It reimplements the regex locally so `scripts/` does not depend on `internal/app/`.
- It sends a POST request to `oracle.stale-mark`. That endpoint is internal. The server does not expose it via MCP.
- If changed files contain no tool names, the script exits `0` as a silent no-op.

## oracle-stale-watch-parameters

- `GET /tools/oracle.stale-report {}` (MCP: `oracle.stale-report`, no parameters): returns `{entries: [{tool_name, guide_doc_ids[], last_commit_sha, last_commit_files[], marked_at}], total_needs_review}`. Entries sort by newest `marked_at` first.
  - The handler computes `guide_doc_ids` live from the RAG index through `ListGuideRelatedTools`. It calls that function once per report regardless of queue size.
  - A tool with no current guide referencing it shows `guide_doc_ids: []`. That happens after a guide deletion or a `related_tools` edit. It is valid, not an error.
- `POST /tools/oracle.stale-resolve {tool_name: string}` (MCP: `oracle.stale-resolve`): sets `tool_name` back to `ok`. It keeps `last_commit_sha` and `last_commit_files` for audit history. If no prior record exists, it creates a new `ok` record. An empty or whitespace `tool_name` returns `400`.

## oracle-stale-watch-example

```bash
# after a commit changes tool.x (and tool.x shares guide-a with tool.y):
curl http://127.0.0.1:6583/tools/oracle.stale-report
# -> {
#   "entries": [
#     {"tool_name": "tool.y", "guide_doc_ids": ["guide-a"], "last_commit_sha": "abc123", "last_commit_files": ["internal/infra/httpapi/tool_x.go"], "marked_at": "..."},
#     {"tool_name": "tool.x", "guide_doc_ids": ["guide-a"], "last_commit_sha": "abc123", "last_commit_files": ["internal/infra/httpapi/tool_x.go"], "marked_at": "..."}
#   ],
#   "total_needs_review": 2
# }

# after you review and confirm the guide for tool.x is still correct:
curl -X POST http://127.0.0.1:6583/tools/oracle.stale-resolve -d '{"tool_name":"tool.x"}'
# -> tool.x leaves the next oracle.stale-report; tool.y stays needs_review until you resolve it
```

## oracle-stale-watch-errors

- Postgres or RAG failure (unavailable or timeout) on any of the 3 endpoints: returns `500` with the original error.
- `oracle.stale-mark` with empty `tool_names`: returns `400` `"tool_names is required"`. `scripts/oracle-stale-mark` skips the call when it extracts zero tools, so a `400` indicates a caller bug.
- `oracle.stale-resolve` with empty `tool_name`: returns `400` `"tool_name is required"`.

## oracle-stale-watch-antipatterns

- Do not call `oracle.stale-mark` directly through MCP. The server hides it by design. Let the commit hook and `scripts/oracle-stale-mark` mark changed tools.
- Do not assume resolving one tool clears sibling tools that share a guide. Resolve operates on one `tool_name` at a time.
- Do not expect full transitive closure when marking. Expansion stops at 1 level by design (see `internal/app/oraclestale/tracker.go`).
- Do not treat `guide_doc_ids: []` as a bug. It is valid after a guide deletion or a `related_tools` edit.
