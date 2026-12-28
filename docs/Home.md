# Ukar

Ukar is a universal, LLM-agnostic control plane for governed agentic software development.
Ukar uses two layers: a single static Go core (`ukar-core`) and a thin TypeScript MCP layer (`ukar-mcp`).
Ukar runs locally across macOS, Linux (including ARM64), and Windows.

> See also the [Ukar GitHub Wiki](https://github.com/samuraisatoshi/ukar/wiki) for the token-efficiency architecture guides.

## Index by Theme

### Getting Started
- [Install](/Install) — Walkthrough for the TUI installer, prerequisites, platform choices, and troubleshooting.
- [Workspaces](/Workspaces) — Workspace types, registration for orchestrator and component workspaces, and session workspace resolution.
- [Configuration](/Configuration) — Native OS service (`install-service.js`), harness registration, environment variables, repository layout, and build commands.
- [Doctor](/Doctor) — Use `ukar-install --doctor` to diagnose a prior install, inspect breakage, and get headless help.

### Daily Workflows & Portability
- [Dev-Best-Practices](/Dev-Best-Practices) — Practical guide for developers and agents in an UKAR-governed repository.
- [Workspace-Portability](/Workspace-Portability) — Export workspaces into Tipiti archives and import them zero-extract over NFSv3.
- [Oracle](/Oracle) — How agents find and use tools without reading every schema.
- [Legacy-Codebase-Bootstrap](/Legacy-Codebase-Bootstrap) — How to onboard a legacy codebase with large files and map code before you read it.
- [Bootstrap](/Bootstrap) — Differences between the three Ukar concepts named "bootstrap".

### Software Factory, Swarm & Comparisons
- [Ontology-Memory-and-Drift](/Ontology-Memory-and-Drift) — Closed-loop domain ontology linking rules, invariants, ADRs, specs, and code with SHA-256 drift detection and auto-injected `≤ 500`-token briefs.
- [Software-Factory-Swarm](/Software-Factory-Swarm) — Run a governed multi-runtime software factory with Parabok, isolated worktrees, local zero-key models, and Grok Bots.
- [Comparison-pstack](/Comparison-pstack) — Side-by-side 8-pillar evaluation of Ukar vs. `pstack` (Kanban FSM, Ontology, formal specs, DDD/540 LOC, Parabok vs. `/arena`, and autonomous bots).
- [Multi-MCP](/Multi-MCP) — Focused MCP servers over one core and their tool groups.
- [A2A](/A2A) — Agent-to-agent identity, liveness, compact `UAP/1` messaging, and trust.
- [Remote-Tailscale-MCP](/Remote-Tailscale-MCP) — Exposing `/mcp/v1/stream` securely to remote bots.

### Architecture, Formal Specs & Decisions
- [Architecture](/Architecture) — Layers, DDD layout, and bounded contexts.
- [Topology](/Topology) — Mermaid diagrams for components, runtime, DDD, RAG, and git flow.
- [Decisions](/Decisions) — Architectural decision log (ADRs) and Parabok experiment campaigns.
- [Roadmap](/Roadmap) — Release and epic status.

### Operations & Distribution
- [IaC-Deploy](/IaC-Deploy) — IaC and deploy contexts, FSMs, tools, and diagrams.
- [Distribution](/Distribution) — Cross-platform binaries, installers, and release flow.
- [Viewer](/Viewer) — Read-only Next.js and tRPC live view of `ukar-core` for board and deploy data.
- [Development](/Development) — Build, run, test, and git flow.

## At a glance

- **Core:** `ukar-core` is a pure Go binary (`CGO_ENABLED=0`). Each OS gets one static binary.
- **MCP layer:** `ukar-mcp` (TypeScript) holds no business logic. It splits into seven focused profile servers: `ukar-code`, `ukar-infra`, `ukar-data`, `ukar-kanban`, `ukar-workspace`, `ukar-system`, and `ukar-security`. It also ships `ukar-core-lean`, short front-door instructions (`< 150` tokens), seven SDLC prompts, and `ukar://playbooks` and `ukar://principles` resources. It supports Antigravity, Claude Code, Codex, OpenCode, and Grok Build through `scripts/register-all.js` with no global `UKAR_WORKSPACE_ID`. See [Multi-MCP](/Multi-MCP).
- **Inference:** Ukar uses local **Ollama** (`embeddinggemma-2:latest` 768d and `gpt-oss:20b`) and optional **Magnitude** (OpenAI-compatible and Anthropic-compatible local API). It needs no external API keys.
- **Storage:** **Postgres + pgvector** provides strict per-workspace isolation.
- **Formal verification and SDLC gates:** Ukar includes Spock specs (`spec/*.spock`), the Attack-the-Premise gate (`PremiseGateThreshold = 2`), and a cross-vendor antagonist (Magnitude or Ollama). It also enforces the `review -> tested` formal drift gate.
- **Multi-runtime hybrid swarm:** Ukar supports OpenCode, Grok Build ACP, headless zero-key CLI, and Grok Cloud remote bots through `/mcp/v1/stream` with scoped RBAC.
- **Discovery:** The **Oracle** (`rag_oracle-search`) is a self-auditing index of tool-usage guides. See [Oracle](/Oracle).
- **Principles:** SOLID, DDD, ports and adapters, and a limit of 540 lines per file (`internal/archtest`).

## Current capabilities

Ukar grew from a small MCP layer into a full governance platform:

- **Kanban governance engine:** Cards, sprints, epics, boards, and gates run on a pure FSM. PreToolUse hooks block code changes without an active cardtask in Claude Code and OpenCode.
- **Domain map:** Language-aware extractors (Go, TypeScript, Kotlin, Swift, and others) build a queryable codebase graph. Agents navigate entities, relations, conformance, and snapshots without reading every file. See [Legacy-Codebase-Bootstrap](/Legacy-Codebase-Bootstrap).
- **RAG and Oracle:** Semantic search covers code (`rag_search`, `rag_snippet`) and tool-usage guides (`rag_oracle-search`).
- **IaC and Deploy:** Manifests, pipelines, gates, and drift checks cover GCP and Azure. This context has its own FSM and visualization tools.
- **A2A (Agent-to-Agent):** A2A manages identity, liveness, messaging, and trust between concurrent agent sessions. See [docs/A2A.md](./A2A.md).
- **Distribution:** Cross-platform shell installers and a Go TUI set up MCP registration and governance hooks or plugins for Claude Code and OpenCode. See [Distribution](/Distribution).

The tool surface spans several hundred tools across seven servers.
Check `ukar-mcp/src/profiles.ts` for exact, current tool counts.
Do not hardcode tool counts in wiki pages, because counts change every sprint.
See [Roadmap](/Roadmap) for release and epic status.
