# Architecture

See [Topology](/Topology) for the full set of diagrams (component, runtime, DDD layers, RAG pipeline, and git flow).
This page summarizes the architecture.

## Two layers

::: mermaid
graph TB
    HAR["Antigravity · Claude Code · Codex · OpenCode · Grok Build"] -->|MCP stdio| MCP
    CLOUD["Grok Cloud Bots"] -->|Streamable HTTP + Scoped RBAC| GW["/mcp/v1/stream"]
    MCP["ukar-mcp · thin (TypeScript)<br/>7 focused servers + ukar-core-lean · front-door & prompts"]
    MCP -->|HTTP /tools/* · UKAR_CORE_URL| CORE
    GW --> CORE
    CORE["ukar-core · Go (fat)<br/>kanban · ontology · GraphRAG · swarm router · formalspec"]
    CORE -->|HTTP| OLL["Ollama (local)<br/>embeddinggemma-2 · gpt-oss:20b"]
    CORE -->|HTTP| MAG["Magnitude (local, optional)<br/>OpenAI + Anthropic API"]
    CORE -->|pgx| PG[("Postgres + pgvector")]
:::

- **ukar-mcp** (TypeScript, MCP SDK, Zod, stdio) is the thin layer with no business logic.
  It also exports the build-time tool catalog (`make mcp-catalog`) embedded inside `ukar-core`.
  It keeps `stdio` as fallback while `ukar-core` serves Streamable HTTP natively.
  It ships short front-door instructions (`< 150` tokens), seven SDLC prompts, and on-demand `ukar://playbooks/{type}` and `ukar://principles/{id}` resources.
  It supports Antigravity, Claude Code, Codex, OpenCode, and Grok Build through `scripts/register-all.js --transport http|stdio` with no global `UKAR_WORKSPACE_ID`.
- **Native Streamable HTTP MCP** (`/mcp/{profile}`) serves MCP `2025-03-26` directly from `ukar-core` with zero Node processes in runtime.
  It serves `core`, `code`, `infra`, `data`, `kanban`, `workspace`, `system`, `security`, and `all` with native Go `ToolPolicy` and in-process `ref:*` capping.
  Direct loopback stays open.
  Proxied or non-loopback requests require `UKAR_API_TOKEN` or a scoped SHA-256-hashed API key stored in PostgreSQL (`mcp_api_keys`).
- **Streamable HTTP MCP Gateway** (`/mcp/v1/stream`) authenticates remote cloud bots with short-lived SHA-256-hashed bearer tokens.
  It reuses the embedded catalog schemas and native Go `ToolPolicy`.
  Each token scopes access to one workspace, one worker, and one cardtask.
  The gateway enforces fail-closed RBAC and revokes tokens atomically on abort or exit.
  ACP workers (`swarmacp`) accept both `http` and `stdio` MCP server specifications.
- **ukar-core** holds every domain: kanban, ontology, DomainMap, hybrid GraphRAG, multi-runtime swarm router (OpenCode, ACP, CLI, Grok Cloud), and local concurrency semaphore.
  It also holds IaC, deploy, ICG, A2A, Spock formal verification drift gates, vault, and other domains.
  It builds as pure Go (`CGO_ENABLED=0`) into one static binary.
- **Discovery:** Ukar exposes hundreds of tools across seven servers.
  No agent reads every schema up front.
  The **Oracle** (`rag_oracle-search`) provides a self-auditing index of tool-usage guides. See [Oracle](/Oracle).
- **Out-of-process inference:** `ukar-core` delegates GPU and inference work to **Ollama** and optional **Magnitude**.
  Local Claude Code, OpenCode, and cross-vendor antagonist reviews need no external API keys.
- **Persistence:** Ukar stores data in Postgres + pgvector with `vector(768)` embeddings.

## DDD layout (ukar-core)

```
cmd/ukar-core/        entrypoint (HTTP server, /health, graceful shutdown)
cmd/ukar-migrate/     applies embedded DB migrations
cmd/ukar-install/     cross-platform Go TUI installer (bubbletea)
internal/domain/     entities + ports — NO imports of infra/app (~48 packages)
  kanban/            Card, Sprint, Epic, Board/Column, Gate + pure governance FSM
  cardtask/          atomic unit of work inside a card (the agent-dispatch granularity)
  context/           Session, QAEntry, KBEntry, TODO, Note
  workspace/         tenant isolation — Workspace, GitGuard, scoping (CD-689)
  domainmap/         CodeEntity, Relation, Contract, Snapshot, DomainView, ScopeState
  rag/               Document, Chunk, Result, Chunker (code + vault + oracle)
  icg/               infrastructure code generation (templates → plan → validate)
  iac/ deploy/       IaC config domains, deploy manifests/pipelines/gates
  eventworkflow/     pub/sub topology, AckProtocol, DLQ — backs A2A messaging
  formalspec/        TLA+ spec analyze/validate/TLC run
  vault/             Obsidian vault read/write/search/compress/dedup
  rbac/              security policy audit/show/update/validate
  pty/ runbook/      execution/ops (async bash, interactive sessions, runbooks)
  reflexion/ skillforge/ skilltelemetry/ usermodel/   agent self-improvement loop
  … and ~30 more (agentregistry, worktree, pathsafe, sdd, lsp, broker, provision, …)
internal/app/        use cases / composition root (one package per domain, mirrors domain/)
internal/infra/      adapters (implement domain ports)
  ollama/            OllamaEmbedder, OllamaLocalInference
  postgres/          pgx pool, golang-migrate runner, PgVectorStore, per-domain repos
  extractor/         language-aware code extractors (Go, TypeScript, Kotlin, Swift, …)
  httpapi/           POST /tools/<name> handlers, one file per domain
```

Do not run `ls` or `grep` on this tree to learn its layout.
Use `domainmap_query` for semantic search over entities.
Use `domainmap_where-is` to map an exact FQN to `file:line`.
See [Legacy-Codebase-Bootstrap](/Legacy-Codebase-Bootstrap) for the full method.

**Dependency rule:** `domain` ← `app` ← composition root.
`infra` implements `domain` ports.
`domain` imports no inner layers.
`app` never imports `infra`.
The composition root and tests inject adapters.
See the layering diagram in [Topology](/Topology#3-ddd-layering-ukar-core).

## RAG pipeline

`Index` runs this path: Document → `Chunker` → per-chunk `Embedder.Embed` (Ollama 768d) → `VectorStore.Upsert` (pgvector).
`Search` runs this path: query → `Embedder.Embed` → `VectorStore.Search` (cosine `<=>`) → reconstruct `Chunk` from metadata → `[]Result`.
Three parallel indices share this pipeline: **code** (`rag_search`), **vault** (`rag_search` with `doc_class`), and **Oracle** (`rag_oracle-search`).
See [Oracle](/Oracle) and [Topology](/Topology#4-rag-pipeline-index--search).

## domain-map bounded context

This bounded context maps a codebase into a queryable graph.
It reuses the same Postgres + pgvector instance.
Entities link to the `embeddings` table through `embedding_id`, with no separate vector store.

- **Domain** (`internal/domain/domainmap`): Contains `CodeEntity` (aggregate root, unique FQN per workspace), `Relation` (implements, embeds, calls, imports, depends, references, plus confidence), `Contract`, `ConformanceResult`, `Snapshot`, `DomainView`, and `ScopeState`. Ports follow **ISP**.
- **Extraction** (`internal/infra/extractor`): Runs language-aware extractors over native AST tools (`go/packages` for Go in default `syntax` or `type_check` mode, plus equivalents for TypeScript, Kotlin, and Swift). The Go binary stays pure Go (`CGO_ENABLED=0`).
- **Use case** (`internal/app/domainmap`): `AnalyzeService` runs `Extract → enrich → upsert → snapshot`. Enrichment embeds each entity through Ollama with bounded concurrency. See [Topology](/Topology#5-domain-map-analyze-pipeline).
- **Agent queries:** Use `domainmap_query` for semantic search, `domainmap_where-is` for exact FQN to `file:line`, and `domainmap_impact` for downstream blast radius. Use `domainmap_gate-check` in CI gates to check cycles, layer violations, and LOC violations.

## kanban bounded context

The kanban context (`EP-001`) ports the UKAR workflow engine into Go.
It provides core governance: cards move through a finite-state machine, WIP limits and quality gates control transitions, and humans approve epics.
**EP-070** moved lifecycle, memory, session, and metrics groups into `workspace`.
It also moved execution and ops (async bash, PTY, runbooks) into `system`.
`kanban` keeps card, sprint, epic, board, gate, and the FSM.

- **Domain** (`internal/domain/kanban`): Contains `Card` (aggregate root), `Sprint`, `Epic`, `Board`/`Column`/`WIPLimit`, `Gate`, and a **pure** governance FSM (`transitions`, `CanMove`, `AllowedTransitions`, `NextStep`). Ports follow ISP. A `Clock` port keeps the domain independent of the system clock.
- **Cardtask** (`internal/domain/cardtask`): Represents the atomic unit of work inside a card. The dispatcher assigns and checks cardtasks for agents. See [Dev-Best-Practices](/Dev-Best-Practices).
- **Use cases** (`internal/app/kanban`, pkg `kbapp`):
  `CardService` enforces the FSM (`ErrInvalidTransition`), `doing` preconditions (groomed, sprint, agent), and board WIP limits (`ErrWipExceeded`).
  `SprintService` and `EpicService` manage lifecycles (G-1 `ErrEpicInProgress`; only humans approve epics).
  `GovernanceService` computes `NextStep` from the pure FSM and manages gates.
  `BoardService` aggregates view, WIP, and stats data.
- **Transport:** The composition root wires `POST /tools/kanban.*` and `POST /tools/cardtask.*` handlers.

## A2A (Agent-to-Agent)

The A2A subsystem manages identity, liveness, communication, and trust between agent sessions.
See **[docs/A2A.md](./A2A.md)** for full maintenance details: components, flows, `UKAR_A2A_ENFORCE`, the SessionEnd hook rule, and common pitfalls.
Agents read the `agent-comm` Oracle guide for usage details.
