# Roadmap

Current release: **Ukar v1.26.1 — Native Shunt Guardrail, Lander Mission Control UI, and Entry/Exit Skills** (`v1.26.1`).

## Epics

| Epic | Target | Title | Status |
|------|--------|-------|--------|
| **EP-008** | `v1.0` | ukar-core Go scaffold, cross-platform build, Ollama ports | ✅ done |
| **EP-009** | `v1.0` | Postgres and pgvector migration | ✅ done |
| **EP-002** | `v1.0` | RAG and domain-map (Go and pgvector) | ✅ done — `Analyze`, `Query`, `Impact`, `Conformance`, `Report`, `Reset` implemented and tested. |
| **EP-001** | `v1.0` | Kanban engine in Go | ✅ done — Domain, FSM, Postgres repositories, app services, and HTTP tools. |
| **EP-003** | `v1.0` | IaC and Deploy services in Go | ✅ done — `iac` and `deploy` contexts with HTTP tools and MCP forwarding. |
| **EP-004** | `v1.0` | ukar-mcp thin layer (Claude Code and OpenCode) | ✅ done — Thin TypeScript MCP adapter and catalog exporter. |
| **EP-005** | `v1.0` | Multi-MCP split (`ukar-code`, `ukar-infra`, `ukar-data`) | ✅ done — Focused profiles on one core. |
| **EP-006** | `v1.0` | Cross-platform distribution and package managers | ✅ done — Pure-Go archives, installers, and checksums. |
| **EP-007** | `v1.0` | Viewer tRPC real-time | ✅ done — Read-only BFF UI for board and deploy views. |
| **EP-MCP-HTTP-01** | `v1.1–v1.3` | Native Go Streamable HTTP MCP, ToolPolicy, and Postgres API keys | ✅ done — Embedded `tool-catalog.json`, 9 HTTP profiles, Go/TS budget parity. |
| **EP-HARNESS-OS-01** | `v1.4` | Harness OS: worker autonomy contract, stack gate, and playbooks | ✅ done — `compile-harnesses.mjs` across 6 harnesses, `kanban.stack-verify`. |
| **EP-TAILNET-MCP-01** | `v1.5` | Tailscale remote MCP for external agents and security hardening | ✅ done — Bearer auth, `?tool_style=underscore`, remote setup docs. |
| **EP-RELEASE-GOV-01** | `v1.6` | Deterministic release, GitHub, and leak-prevention governance | ✅ done — Native `leak_guard`, `release.preflight`, `release.push`, `github.pr-*`. |
| **EP-ANTILOOP-01** | `v1.7` | Anti-hallucination failed-attempt ledger and post-compaction resume | ✅ done — Migration `0167`, loop detection, `<= 400`-token `context.compact-resume`. |
| **EP-DIST-CI-01** | `v1.8` | Automated GitHub Release packaging and current docs/ADRs | ✅ done — `.github/workflows/release.yml`, harness bundle, docs/ADRs 013–015. |
| **EP-WEB-CONSOLE-01** | `v1.9` | Web console governance parity | ✅ done — `/governance` UI for API keys, stack verify, TSV trail, anti-loop resume. |
| **EP-PUBLIC-BREW-01** | `v1.10` | Public repository hardening, defensive `.gitignore`, and Homebrew tap | ✅ done — Defensive `.gitignore`, GitHub Releases packaging templates, public repo hardening, `Formula/ukar.rb`. |
| **EP-ONTO-KNOWLEDGE-01** | `v1.11` | Ontology as living source of knowledge | ✅ done — Real ADR/spec/DomainMap miners, quarantined `ontology.mine`, `ontology.brief`, and proactive agent injection. |
| **EP-WS-ISOLATION-01** | `v1.12` | Zero-trust strict workspace isolation | ✅ done — Fail-closed `workspace_id` schemas, isolated PTY/refs, admin key guards, adversarial E2E. |
| **EP-WS-BOUNDARY-01** | `v1.13` | Cross-workspace harness and Git pre-push boundary gate | ✅ done — Blocks cross-repo mutations outside session group, active-card pre-push gate. |
| **EP-PLUGIN-CONTRACT-01** | `v1.13` | Generic external plugin interface and contract consumer | ✅ done — `extplugin` port, cached probe, `ukar-cli plugin`, `--with-plugin` registrar. |
| **EP-MULTI-FACTORY-SWARM-01** | `v1.14` | Multi-factory native swarm and dual-mode providers (ADR-016) | ✅ done — `RuntimeNative` default, dynamic `GitRoot`, dual-mode Grok/Gemini `WorkerFactory`, OS Keyring + `/providers` panel, Postgres squads, boundary LOW fixes. |
| **EP-A2A-COMPACT-REMOTE-01** | `v1.15` | Compact `UAP/1` TSV wire format and remote API-key A2A (ADR-017) | ✅ done — Escaped 10-column TSV codec (`-67.5%` tokens vs `ASD-STE100` prose in Parabok `H4`), remote scoped `mcp_api_keys` A2A auth under `enforce`, exact `/` and `/web` redirect fix. |
| **EP-ONTO-WORKFLOW-01** | `v1.16` | Ontology-enforced deterministic workflow and zero-opt-in gates (ADR-018) | ✅ done — Multi-workspace parity, diff-scoped ontology checks, anti-self-waive `Author != Judge`, doing-card file gates, persistent mine hashes (`v1.16.1`). |
| **EP-CORE-OPS-HARDENING-01** | `v1.17` | Core operational hardening and test determinism | ✅ done — `workspace.relocate`, stale review gate auto-resolution, daemon healthcheck probe, deterministic grooming tests. |
| **EP-ONTO-EDGE-VERIFICATION-01** | `v1.18` | Deterministic ontology edge verification and non-regressing bootstrap | ✅ done — `ontology.edges-verify`, SHA-256 drift coverage, quarantine reject edge cascade. |
| **EP-AI-CONFIG-01** | `v1.19–v1.20` | Config-driven AI providers, multi-protocol routing, and fail-closed role models | ✅ done — `config/ai-providers.yaml`, heterogeneous per-role routing (`v1.20.0`), zero hardcoded model literals (`no_hardcoded_models_test.go`). |
| **EP-WS-PORTABILITY-01** | `v1.19` | Portable workspace export and zero-extract NFSv3 import via Tipiti | ✅ done — `.tipiti` streaming export, pure-Go NFSv3 client, LLM-agent install guide, fresh-DB Issue #17 fixes (`v1.19.3`). |
| **EP-REMOTE-DB-01** | `v1.21` | BYO remote PostgreSQL (Neon, Supabase, Aiven, Railway, Custom), host path bindings, and Split DB | ✅ done — Shipped in `v1.21.0`; Gemini `gemini-embedding-001` fix in `v1.21.1`. |
| **EP-MANS-SIDECAR-EVAL-01** | `v1.22` | Optional MANS episodic memory sidecar (`mans.ukar.memory.v1`) | ✅ done — Boot recall + bounded FIFO async hooks shipped in `v1.22.0`; `RetryInfo` backoff and `422` parity in `v1.22.1`. |
| **EP-MANS-SWARM-MEMORY-01** | `v1.23` | MANS contract fixes, compaction re-anchor, and collective swarm memory; ontology edge retargeting and unlink | ✅ done — Shipped in `v1.23.0` and `v1.23.1`. |
| **EP-DECISION-REVIEW-01** | `v1.24` | DDR review lifecycle and PostgreSQL review policy (Issue `#36`) | ✅ done — `proposed → approved → live → superseded\|rejected`, TOCTOU hash guard, ontology and MANS terminal hooks. |
| **EP-FORMAL-PROPTEST-01** | `v1.24` | Trace-validation-first spec conformance (Issue `#35`) | ✅ done — `formal-spec.proptest-scaffold`, `conformance-verify`, SHA-256 attestation. |
| **EP-DIST-CONDA-UX-01** | `v1.24.0–v1.24.3` | Zero-clone Homebrew/Conda packaging, functional docs, Mission Control, `brew trust`, no-harness-install, and dynamic macOS `pgvector` | ✅ done — Shipped across `v1.24.0–v1.24.3` (`prefix.dev/samuraisatoshi/tap`, `embed_hash` decoupling, `resolveMacServerFormula`). |
| **EP-ORG-CHART-LANDER-01** | `v1.25` | Org-Chart swarm roles (Researcher, EM, Perf Demon, Lander), claim-first gate, and single-writer `main` landing | ✅ done — `OrgRole`, `kb_card_claims`, `swarm_landing_queue` (`uq_swarm_landing_verifying`), `spec/org_chart_lander.spock`, 6 `ukar-kanban` MCP tools. |
| **EP-V126-NEXT-01** | `v1.26` | Native multi-harness read shunt, Lander Mission Control UI + optional pre-release gate, and Kanban entry/exit skills | ✅ done — Native read shunt (`ukar-shunt.js`, `file.read` HTTP 422), `swarm.claims-list` + Mission Control `/governance` Lander panel + optional `require_lander` gate, and `ukar-frame` / `ukar-unslop` SDLC prompts. |

## Foundation Phases (`v1.0`) ✅

### Phase 1 — Go core and Postgres (`EP-008`, `EP-009`)
- Builds `ukar-core` with `CGO_ENABLED=0` across five OS/architecture targets (`darwin/amd64`, `darwin/arm64`, `linux/amd64`, `linux/arm64`, `windows/amd64`).
- Integrates local Ollama (`Embedder`, `LocalInference`), `pgx`, `golang-migrate`, and `pgvector` (`vector(768)`).

### Phase 2 — RAG and domain-map (`EP-002`)
- **RAG core ✅**: `FixedSizeChunker` and `ragapp.Service` (`Index`, `Search`) backed by Ollama 768d embeddings and pgvector.
- **domain-map ✅**: Pure-Go `GoExtractor`, recursive-CTE relation queries, migrations `0003`–`0008`, and all six application services in `internal/app/domainmap/`:
  - `AnalyzeService` (`service.go`)
  - `Query` (`query_service.go`)
  - `Impact` (`impact_service.go`)
  - `Conformance` (`conformance_service.go`)
  - `Report` (`report_service.go`)
  - `Reset` (`reset_service.go`)

### Phase 3 — Kanban engine (`EP-001`)
- Pure domain model in `internal/domain/kanban` with FSM rules, WIP limits, `Clock` port, and `CardTask` contracts.
- Postgres repositories (`kb_epics`, `kb_sprints`, `kb_cards`, `kb_criteria`, `kb_dependencies`, `kb_gates`, `kb_columns`) and governance HTTP tools.

### Phase 4 — IaC, Deploy, and Viewer (`EP-003`, `EP-007`)
- Bounded contexts for `iac` and `deploy` with drift detection ports, promotion gates, and fail-fast cloud adapters.
- Read-only `ukar-viewer` BFF UI for live board and deploy visibility.

## Platform Governance Releases (`v1.1–v1.11`)

- **`v1.1–v1.3` (`EP-MCP-HTTP-01`) ✅**: Embedded MCP catalog in `ukar-core`, native Streamable HTTP `/mcp/<profile>`, Go/TS `mcppolicy` parity, and Postgres API keys.
- **`v1.4` (`EP-HARNESS-OS-01`) ✅**: Single-source compiler for six harnesses (`antigravity`, `claude-code`, `codex`, `cursor`, `grok`, `opencode`), worker contract, and `git patch-id --stable` `kanban.stack-verify`.
- **`v1.5` (`EP-TAILNET-MCP-01`) ✅**: Generic Tailscale remote MCP support for external agents, Bearer token auth, and `?tool_style=underscore` compatibility mode.
- **`v1.6` (`EP-RELEASE-GOV-01`) ✅**: Native `leak_guard` detector (`no-hardcoded-secrets`, `no-tailscale-host-or-ip-leak`, `no-local-user-path-leak`), `release.preflight`, fail-closed `release.push`, `github.pr-create`, `github.pr-merge`, and `github.repo-harden`.
- **`v1.7` (`EP-ANTILOOP-01`) ✅**: Migration `0167_failed_attempt_ledger`, card/session-scoped loop detection, and bounded `<= 400`-token `context.compact-resume` wired into all six harnesses.
- **`v1.8` (`EP-DIST-CI-01`) ✅**: Automated GitHub Release workflow (`.github/workflows/release.yml`), compiled harness bundle in `scripts/package.sh`, and refreshed `Roadmap`, `Topology`, `Distribution`, and ADRs `013–015`.
- **`v1.9` (`EP-WEB-CONSOLE-01`) ✅**: Added `/governance` view in `ukar-web` for scoped MCP API keys, `Author != Judge` stack verification, one-click TSV decision trail export, and anti-loop compact resume, with CI build/test checks in `ci.yml` and `release.yml`.
- **`v1.10` (`EP-PUBLIC-BREW-01`) ✅**: Hardened `.gitignore` defensively and aligned Homebrew and winget templates with GitHub Releases. Added `packaging/render_test.sh` to CI. Switched `samuraisatoshi/ukar` to public with rulesets and secret scanning, and published `Formula/ukar.rb` to `samuraisatoshi/homebrew-tap`.
- **`v1.11` (`EP-ONTO-KNOWLEDGE-01`) ✅**: Implemented real ADR, formal spec, and DomainMap brownfield miners with TBox edges. Wired quarantined LLM mining (`ontology.mine`) and proactive `ontology.brief` injection in `kanban.next-step` and `context.compact-resume`.
- **`v1.16` (`EP-ONTO-WORKFLOW-01`) ✅**: Verified `spec/ontology_workflow_enforcement.spock` (`7/7` models) and adopted **ADR-018**. Enforced multi-workspace gate parity, zero opt-in scope/diff ontology gates with hash short-circuiting, ontology-enriched antagonist reviews, anti-self-waive `Author != Judge` rules, server-side `doing`-card `file.*` gates, and Go `go/types` interface-dispatch `orphan-entity` resolution.

> The kanban board is the authoritative source for active card status.
> `scripts/check-docs-roadmap.sh` blocks domain-map roadmap-versus-code drift in CI.
