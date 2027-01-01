<p align="center">
  <img src="assets/ukar-banner.svg" alt="Ukar — Governed AI Engineering Control Plane" width="760" />
</p>

# Ukar

> **Give your coding agents memory, method, and hard safety rails — without changing your editor or LLM.**
>
> *Ukar* is a causative verb in **Old Tupi** (*"to order, compel, cause to do"*), a classical Indigenous language of the Tupi-Guarani family from Brazil, whose living descendant *Nheengatu* is still spoken across the Amazon basin.

Ukar is a universal, LLM-agnostic control plane for governed agentic software development.
It uses two layers: a single static Go core (`ukar-core`) and a thin TypeScript MCP layer (`ukar-mcp`).
Ukar runs locally across macOS, Linux (including ARM64), and Windows, turning **Antigravity**, **Claude Code**, **Codex**, **Cursor**, **OpenCode**, **Grok Build**, and **Grok Bots** into disciplined, verifiable teammates.

### Why the Logo?

The Ukar emblem mirrors both the architecture and the cultural roots of the project:

- **Nested hexagons:** represent Hexagonal Architecture (Ports & Adapters), isolating pure domain rules inside a strict control-plane boundary.
- **Five colored vertex nodes feeding inward:** represent a multi-agent swarm (local models, cloud models, and autonomous bots) converging through governed ports.
- **The white `U`, sky-blue `>` chevron, and crimson base bar:** show Ukar commanding execution (`>`) above a hard deterministic safety gate (`—`) that checks work before it advances.
- **The top Amazonian ribbon** (river blues, rainforest emerald, sunlight amber, tropical magenta, and crimson): honors the Amazon basin and the Old Tupi / *Nheengatu* origins of the name.

## Index by Theme

### Getting Started
- [Setup Guide](../SETUP-GUIDE.md) — Platform setup (macOS, Linux, Windows), PostgreSQL / BYO remote DB, AI providers, and troubleshooting fixes.
- [Install](Install.md) — Walkthrough for the TUI installer, prerequisites, platform choices, and troubleshooting.
- [Harness Setup](Harness-Setup.md) — Per-harness configuration (`claude`, `opencode`, `antigravity`, `codex`, `cursor`, `grok`), global vs. project MCP, and leak prevention.
- [Workspaces](Workspaces.md) — Workspace types, registration for orchestrator and component workspaces, and session workspace resolution.
- [Configuration](Configuration.md) — Native OS service (`install-service.js`), harness registration, environment variables, repository layout, and build commands.
- [Mission Control](Mission-Control.md) — Built-in web interface (`/web/`), all 14 views, embedded guides, and remote HTTPS login.
- [Doctor](Doctor.md) — Use `ukar-install --doctor` to diagnose a prior install, inspect breakage, and get headless help.

### Daily Workflows & Portability
- [User Best Practices & Prompts](User-Best-Practices.md) — Natural-language `"mcp ukar <request>"` prompt cookbook and daily habits.
- [Context Memory Economy](Context-Memory-Economy.md) — Save context tokens without compaction loops using per-sprint sessions, Kanban, and Vault docs.
- [Dev-Best-Practices](Dev-Best-Practices.md) — Practical guide for developers and agents in an UKAR-governed repository.
- [Workspace-Portability](Workspace-Portability.md) — Export workspaces into Tipiti archives and import them zero-extract over NFSv3.
- [Oracle](Oracle.md) — How agents find and use tools without reading every schema.
- [Legacy-Codebase-Bootstrap](Legacy-Codebase-Bootstrap.md) — How to onboard a legacy codebase with large files and map code before you read it.

### Software Factory, Swarm & Comparisons
- [Agent Swarms Guide](Agent-Swarms-Guide.md) — Run swarms with headless CLIs (`agy`, `opencode`, `grok`, `claude`), Grok Bots, Ollama, Magnitude, and cloud APIs.
- [Ontology-Memory-and-Drift](Ontology-Memory-and-Drift.md) — Closed-loop domain ontology linking rules, invariants, ADRs, specs, and code with SHA-256 drift detection and auto-injected `≤ 500`-token briefs.
- [Software-Factory-Swarm](Software-Factory-Swarm.md) — Run a governed multi-runtime software factory with Parabok, isolated worktrees, local zero-key models, and Grok Bots.
- [Comparison-pstack](Comparison-pstack.md) — Side-by-side 8-pillar evaluation of Ukar vs. `pstack` (Kanban FSM, Ontology, formal specs, DDD/540 LOC, Parabok vs. `/arena`, and autonomous bots).
- [Multi-MCP](Multi-MCP.md) — Focused MCP servers over one core and their tool groups.
- [A2A](A2A.md) — Agent-to-agent identity, liveness, compact `UAP/1` messaging, and trust.
- [Remote-Tailscale-MCP](Remote-Tailscale-MCP.md) — Exposing `/mcp/v1/stream` securely to remote bots.

### Architecture, Formal Specs & Decisions
- [Architecture](Architecture.md) — Layers, DDD layout, and bounded contexts.
- [Topology](Topology.md) — Mermaid diagrams for components, runtime, DDD, RAG, and git flow.
- [Decisions](Decisions.md) — Architectural decision log (ADRs) and Parabok experiment campaigns.
- [Roadmap](Roadmap.md) — Release and epic status.

### Operations & Distribution
- [IaC-Deploy](IaC-Deploy.md) — IaC and deploy contexts, FSMs, tools, and diagrams.
- [Distribution](Distribution.md) — Cross-platform binaries, installers, and release flow.
- [Viewer](Viewer.md) — Read-only Next.js and tRPC live view of `ukar-core` for board and deploy data.
- [Development](Development.md) — Build, run, test, and git flow.

## At a glance

- **Core:** `ukar-core` is a pure Go binary (`CGO_ENABLED=0`). Each OS gets one static binary.
- **MCP layer:** `ukar-mcp` (TypeScript) holds no business logic. It splits into seven focused profile servers: `ukar-code`, `ukar-infra`, `ukar-data`, `ukar-kanban`, `ukar-workspace`, `ukar-system`, and `ukar-security`. It also ships `ukar-core-lean`, short front-door instructions (`< 150` tokens), seven SDLC prompts, and `ukar://playbooks` and `ukar://principles` resources. It supports Antigravity, Claude Code, Codex, OpenCode, and Grok Build through `scripts/register-all.js` with no global `UKAR_WORKSPACE_ID`. See [Multi-MCP](Multi-MCP.md).
- **Inference:** Ukar uses local **Ollama** (`embeddinggemma-2:latest` 768d and `gpt-oss:20b`) and optional **Magnitude** (OpenAI-compatible and Anthropic-compatible local API). It needs no external API keys.
- **Storage:** **Postgres + pgvector** provides strict per-workspace isolation.
- **Formal verification and SDLC gates:** Ukar includes Spock specs (`spec/*.spock`), the Attack-the-Premise gate (`PremiseGateThreshold = 2`), and a cross-vendor antagonist (Magnitude or Ollama). It also enforces the `review -> tested` formal drift gate.
- **Multi-runtime hybrid swarm:** Ukar supports OpenCode, Grok Build ACP, headless zero-key CLI, and Grok Cloud remote bots through `/mcp/v1/stream` with scoped RBAC.
- **Discovery:** The **Oracle** (`rag_oracle-search`) is a self-auditing index of tool-usage guides. See [Oracle](Oracle.md).
- **Principles:** SOLID, DDD, ports and adapters, and a limit of 540 lines per file (`internal/archtest`).

## Current capabilities

Ukar grew from a small MCP layer into a full governance platform:

- **Kanban governance engine:** Cards, sprints, epics, boards, and gates run on a pure FSM. PreToolUse hooks block code changes without an active cardtask in Claude Code and OpenCode.
- **Domain map:** Language-aware extractors (Go, TypeScript, Kotlin, Swift, and others) build a queryable codebase graph. Agents navigate entities, relations, conformance, and snapshots without reading every file. See [Legacy-Codebase-Bootstrap](Legacy-Codebase-Bootstrap.md).
- **RAG and Oracle:** Semantic search covers code (`rag_search`, `rag_snippet`) and tool-usage guides (`rag_oracle-search`).
- **IaC and Deploy:** Manifests, pipelines, gates, and drift checks cover GCP and Azure. This context has its own FSM and visualization tools.
- **A2A (Agent-to-Agent):** A2A manages identity, liveness, messaging, and trust between concurrent agent sessions. See [A2A](A2A.md).
- **Distribution:** Cross-platform shell installers and a Go TUI set up MCP registration and governance hooks or plugins for Claude Code and OpenCode. See [Distribution](Distribution.md).

The tool surface spans several hundred tools across seven servers.
Check `ukar-mcp/src/profiles.ts` for exact, current tool counts.
Do not hardcode tool counts in wiki pages, because counts change every sprint.
See [Roadmap](Roadmap.md) for release and epic status.
