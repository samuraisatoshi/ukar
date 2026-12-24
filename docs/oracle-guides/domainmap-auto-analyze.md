---
title: "domainmap auto-analyze post-commit guide"
namespace: oracle
tags: [domainmap, auto-analyze, post-commit, rag-index, graphify, pipeline, async-analyze, tree-sitter, review-gate, workspace]
domain: workflows
related_tools: [domainmap_analyze, domainmap_analyze-async, domainmap_analyze-status, domainmap_rag-index, domainmap_rag-index-status]
search_phrases:
  - domainmap analyze post-commit pipeline auto-analyze async review gate freshness
  - domainmap analyze-async analyze-status rag-index extractors graphify tree-sitter
  - domainmap manual analyze when to use reset new extractor workspace_id
  - domainmap analyze synchronous graph without inline embedding asynchronous lazy EP-118
  - fleet worker drains pending embedding entities in batch pgvector eventually consistent
  - why rag-search for code does not find a newly analyzed entity eventually consistent
  - pgvector is not the bottleneck Ollama single-slot embedding generation is the bottleneck
  - why not use synchronous domainmap analyze for a large module use analyze-async
  - incremental content-hash only new or changed entities re-embed debounce fleet cap
---

## domainmap-auto-analyze

Since CD-GRAPHIFY-005, each git commit with source code changes automatically starts the pipeline: `analyze-async`, then poll, then `rag-index`.
The supported extensions are `.go`, `.py`, `.ts`, `.kt`, `.swift`, `.c`, `.cpp`, `.cs`, `.rs`, and `.dart`.
Normal workflows do not need manual steps.
The script `scripts/hooks/async-analyze.js` runs detached and does not block the terminal.
It writes logs to `/tmp/ukar-analyze-<sha>.log`.
This pipeline satisfies `ReviewFreshnessGate` automatically.
The kanban transition `doing` to `review` passes without a manual `domainmap_analyze` when the commit contains source code.
Under EP-118, the hook debounces each workspace for 20 seconds.
The fleet limits analysis to 2 concurrent jobs.

## ep118-embedding-desacoplado

Under EP-118, many sessions and workspaces share one single-slot Ollama embedder.
Therefore, analyze writes only the graph (`dm_entities` and `dm_relations` via tree-sitter) synchronously and does not embed inline.
Embedding runs asynchronously and lazily.
A fleet worker drains pending entities (`embedding_id` is NULL) in batches via `/api/embed` with `input[]`.
The worker uses low concurrency and per-workspace fairness, then upserts vectors into `pgvector`.

This design has these effects:
- Structural navigation (`where-is`, `query`, `impact`, `implementors`) updates immediately.
- Semantic code search (`domainmap_rag-search`) is eventually consistent. Results appear after the worker embeds the entity.
- Incremental content-hash checks re-embed only new or changed entities.
- Do not use synchronous `domainmap_analyze` for large modules, because a connection timeout can stop it. Use `domainmap_analyze-async`.
- `pgvector` only stores vectors. The historical bottleneck is Ollama embedding generation, which now runs in off-path batches.

## pipeline-post-commit

`post-commit.sh` runs four non-blocking tasks in parallel:
1. Rebuild `ukar-core` when `.go` files change.
2. Run vault delta reindex when `.md` files change.
3. Run infra reindex when `.sh`, `.tf`, or `.yaml` files change.
4. Run domainmap analyze via `async-analyze.js` when source code files change.

For domainmap, the hook detects source files with `git show --name-only` and starts `async-analyze.js` in the background.
The script follows these steps:
1. Debounce per workspace. Skip if an analyze ran less than 20 seconds ago.
2. Call `POST /tools/domainmap.analyze-async`.
3. Poll `POST /tools/domainmap.analyze-status` with backoff and a 60-second timeout. Analysis finishes fast after EP-118 because it writes only the graph.
4. Call `POST /tools/domainmap.rag-index` when analysis completes.

## analyze-async-api

Send the `X-Ukar-Workspace` header on every call to set the correct scope.

- `POST /tools/domainmap.analyze-async` with `{"workspace_id": "UKAR", "root": "/path/to/repo"}`:
  - Returns HTTP 202 with `{"workspace_id": "...", "job_id": "uuid", "status": "started"}`. The `job_id` field is never empty.
  - When the global cap of 2 single-root analyses is full, a new job gets HTTP 429 with a `Retry-After` header.
  - The 429 body contains `{"error", "workspace_id", "retry_after_seconds"}`. The endpoint never returns 202 with an empty `job_id`.
  - A workspace that already has a running job receives the same `job_id`, even when the cap is full.
  - `async-analyze.js` treats a missing `job_id` as a silent skip. The next commit triggers the pipeline again.
- `POST /tools/domainmap.analyze-status` with `{"job_id": "uuid", "workspace_id": "UKAR"}`:
  - Returns `{"status": "running"|"done"|"error", "entity_count": N, "relation_count": N, "finished_at": "ISO8601"}`.
- `POST /tools/domainmap.rag-index` with `{"workspace_id": "UKAR"}`:
  - Returns HTTP 202 with `{"job_id": "uuid", "status": "started"}`.
  - `RAGIndexService.checkRateLimit` enforces a 1-hour cooldown per workspace. A call before 1 hour since the last successful reindex returns HTTP 429.
  - `{"workspace_id": "...", "force": true}` bypasses only that cooldown. It never bypasses the running-job guard (`RAGIndexJobManager.Start`).
  - When a job already runs, `force=true` returns the same `job_id` and `created=false`. This matches the behavior without `force`.
  - Use `force=true` only to rerun manually after you fix the indexing pipeline. Do not use it as a default.

## mcp-tools-domainmap

Use each tool for its matching task:
- `domainmap_analyze-async`: Reindex a full repository after a reset or after you add a new extractor. Provide `workspace_id` and `root`.
- `domainmap_analyze-status`: Poll a `job_id` manually to check completion.
- `domainmap_rag-index`: Reindex entities and relations in semantic RAG without re-analysis. Use this after data migrations.
- `domainmap_entity-list`: List extracted entities for a workspace.
- `domainmap_rag-search`: Run semantic search over code to find implementations, patterns, and callers.
- `domainmap_impact`: Check the blast radius of a changed file or entity.
- `domainmap_view`: Return a markdown report of the domain map snapshot.

## graphify-extractors

EP-GRAPHIFY provides extractors that use a two-pass pattern.
Pass 1 extracts entities (`EXTRACTED`). Pass 2 infers call edges (`INFERRED`).
The server registers all extractors in `cmd/ukar-core/register_data.go`.

- Tree-sitter AST extractors (7):
  - TypeScript (`TSTSFileExtractor`)
  - Python (`PyTSFileExtractor`)
  - C# (`CSTSFileExtractor`)
  - C (`CTSFileExtractor`)
  - C++ (`CppTSFileExtractor`)
  - Swift (`SwiftTSFileExtractor`): Maps `protocol_declaration` to `EntityKindInterface`. Uses known-protocol lookup to choose `Embeds` or `Implements`.
  - Kotlin (`KotlinTSFileExtractor`): Maps the `interface` keyword to `EntityKindInterface`. Maps `delegation_specifier` to `Embeds` or `Implements`.
- Dedicated native extractor: Go (`GoExtractor`).
- Basic non-tree-sitter extractors: Rust (`RustExtractor`) and Dart (`DartExtractor`). Commits for `.rs` and `.dart` trigger the pipeline and create entities with lower granularity than tree-sitter extractors.
- Specialized extractors: LSP and Makefile.

## auto-analyze-e-review-gate

The post-commit pipeline updates `FinishedAt` for analyze and `rag-index` in Postgres.
Under CD-919, `PgJobTimestampRepo` persists these timestamps in Postgres instead of memory.
`ReviewFreshnessPort` compares `FinishedAt` with `card.StartedAt`.
When both analyze and `rag-index` finish after the card starts, the gate passes.
Restarting `ukar-core` does not reset the gate, because the next request reads timestamps from Postgres.
To check the gate state, run `domainmap_gate-check` or `kanban_gate-run card_id="CD-XXX"`.
If the gate fails after a commit, check `/tmp/ukar-analyze-<sha>.log` to confirm job completion and the correct `workspace_id`.

## when-to-run-manual-analyze

Run manual analysis in these two cases:
1. After `domainmap_reset` on a workspace. The reset deletes all entities, so re-analysis is mandatory.
2. After you add an extractor for a new language. Re-analysis adds entities for the new language.

Run a full re-analysis in this order:
1. `domainmap_analyze-async workspace_id="UKAR" root="/Users/alice/Documents/DevLabs/typescript/ukar"`
2. `domainmap_analyze-status job_id="<id>"`
3. `domainmap_rag-index workspace_id="UKAR"`

To disable the hook temporarily, delete the `CD-GRAPHIFY-005` block from `scripts/hooks/post-commit.sh`. Restore it afterward.

## troubleshoot-auto-analyze

- No log file in `/tmp`: The commit contains only `.sh`, `.js`, or `.md` files. Only source code triggers the hook.
- `ukar-core` unreachable (`no response` in log): Start the server with `./dev/run.sh`.
- Poll timeout (120 seconds): The repository is large. Wait or check CPU load.
- No entities appear, or `entity-list` is empty after a commit: Check `workspace_id` in `/tmp/ukar-analyze-<sha>.log`. If wrong, rerun `domainmap_analyze-async` with the correct `workspace_id`.
- Analyze reports an error: Read the `error` field in `domainmap_analyze-status` and check the syntax of the indexed code.
- `rag-index` skipped: Analyze failed first. Rerun `domainmap_rag-index` manually after analyze succeeds.
