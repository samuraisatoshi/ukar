title: "oracle-guide-factory - grounding to LLM draft to lint to review queue pipeline for oracle guides (5 tools)"
namespace: oracle
domain: tools
tags: [oracle, guide-factory, grounding, draft, lint, review-queue, pipeline, batch, approve, reject]
related_tools: [oracle.guide-factory-run, oracle.guide-factory-batch, oracle.guide-factory-approve, oracle.guide-factory-reject, oracle.guide-factory-list, rag.oracle-index, oracle.reindex]
search_phrases:
  - how to generate an oracle guide automatically from real code
  - oracle guide draft pipeline grounding llm lint
  - oracle guide factory run batch approve reject list
  - approving an oracle guide draft does not index it automatically
  - grounding error when running guide factory
  - oracle guide draft review queue pending_review

## oracle-guide-factory

`oracle.guide-factory-*` (EP-106 Wave 3, GF-T01-T04) generates oracle guide drafts from real source code, never from LLM memory. The pipeline has four stages:

1. `GroundingCollector` scans `internal/infra/httpapi` (Go) and `ukar-mcp/src/tools` (TypeScript) for the real tool handler and registration. If neither side matches, it sets `Found=false`.
2. `DraftGenerator` calls an LLM (`gpt-oss:120b-cloud` via Ollama Cloud) with that code in the prompt. It reuses the shared process connection and cooldown state. It refuses to call the LLM without grounding (`ErrNoGrounding`).
3. `ReviewQueue` lints the markdown with the real `OracleChunker` for production guides. It checks the 5 canonical sections (overview, `-parameters`, `-example`, `-errors`, `-antipatterns`). It queues the item as `pending_review` even if lint fails, and it attaches lint issues.
4. A human reviews items through `oracle.guide-factory-list` and runs `oracle.guide-factory-approve` or `oracle.guide-factory-reject`.

`oracle.guide-factory-run` runs the pipeline for one tool. `oracle.guide-factory-batch` runs the same pipeline sequentially over a list (never concurrently, by design) and returns one summary.

## oracle-guide-factory-parameters

- `POST /tools/oracle.guide-factory-run {tool_name: string}`: `tool_name` is mandatory. Returns `400` `"tool_name is required"` when empty or whitespace.
- `POST /tools/oracle.guide-factory-batch {tool_names: string[]}`: `tool_names` must be a non-empty list. Returns `400` `"tool_names is required"` when empty. Calls `RunOne` in array order with no parallelism.
- `POST /tools/oracle.guide-factory-approve {id: string}`: `id` is mandatory (`400` when empty). Use the `ReviewItem` ID returned by run, batch, or list.
- `POST /tools/oracle.guide-factory-reject {id: string, reason?: string}`: `id` is mandatory. `reason` is optional. The API stores `reason` even when empty.
- `GET /tools/oracle.guide-factory-list?status=<pending_review|approved|rejected>`: `status` is optional. Defaults to `pending_review`.

## oracle-guide-factory-example

```bash
# run the pipeline for one tool with real grounding (Go + TS)
curl -X POST http://127.0.0.1:6583/tools/oracle.guide-factory-run -d '{"tool_name":"tool-advisor"}'
# -> 201 {"id":"tool-advisor-1","tool_name":"tool-advisor","markdown":"...","go_file":"...","ts_file":"...",
#         "model":"gpt-oss:120b-cloud","lint_passed":true,"status":"pending_review"}

# run a batch over several tools without stopping on errors
curl -X POST http://127.0.0.1:6583/tools/oracle.guide-factory-batch -d '{"tool_names":["tool-advisor","missing-tool"]}'
# -> 200 {"processed":2,"enqueued":1,"errors":[{"tool_name":"missing-tool","error":"guidefactory: no grounding for tool: missing-tool"}]}

# list the pending review queue (default status)
curl http://127.0.0.1:6583/tools/oracle.guide-factory-list
# -> 200 {"items":[{"id":"tool-advisor-1","status":"pending_review","lint_passed":true,...}]}

# approve a draft (only changes status; does not write docs/oracle-guides or reindex)
curl -X POST http://127.0.0.1:6583/tools/oracle.guide-factory-approve -d '{"id":"tool-advisor-1"}'
# -> 200 {"id":"tool-advisor-1","status":"approved"}

# reject a draft with a reason, even if lint passed
curl -X POST http://127.0.0.1:6583/tools/oracle.guide-factory-reject -d '{"id":"tool-advisor-1","reason":"outdated example"}'
# -> 200 {"id":"tool-advisor-1","status":"rejected"}
```

## oracle-guide-factory-errors

- Missing or empty `tool_name`, `tool_names`, or `id`: returns `400`.
- Tool with no matching Go or TS code (`GroundingCollector.Found=false`): returns `422` `"guidefactory: no grounding for tool: <name>"` (`ErrNoGrounding`). The pipeline creates no draft. In `-batch`, the error enters `errors[]` and the rest of the batch continues.
- `oracle.guide-factory-approve` on an item with failed lint: returns `409` `"guidefactory: cannot approve a draft that failed lint"` (`ErrLintFailed`). Fix or regenerate the draft first.
- Real LLM failure (Ollama unavailable, timeout, cooldown limit without fallback): returns `500` with the original error.
- Persistence failure (Postgres unavailable): returns `500` on any of the 5 endpoints.

## oracle-guide-factory-antipatterns

- Do not expect `oracle.guide-factory-approve` to index the guide in oracle RAG. It only sets status to `approved`. Writing `docs/oracle-guides/<tool>.md` and running `rag_oracle-index` or `oracle.reindex` is a separate manual step.
- Do not expect `-batch` to run in parallel. It runs sequentially by design, so large batches scale linearly with tool count.
- Do not treat `422` (`ErrNoGrounding`) as a pipeline bug. It means `GroundingCollector` found no literal `HandleFunc` or `registerTool` match. Fix the code lookup or accept that the tool has no guide; never fabricate content.
- Do not try to approve an item with `lint_passed: false`. `ErrLintFailed` blocks approval by design. Regenerate or fix the draft first.
- Do not assume `oracle.guide-factory-list` without `status` returns every item. The default filter is `pending_review`, not all statuses.
