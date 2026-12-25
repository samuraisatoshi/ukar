# Decisions (ADR Log)

This document records binding architectural and process decisions.

## ADR-001 — Project name: Ukar
All artifacts, binaries, MCP servers, and documentation use the **Ukar** name (`ukar-core`, `ukar-mcp`, `ukar-web`).

## ADR-002 — Two layers: Go core and thin MCP
`ukar-core` (Go) contains all business logic. A thin MCP layer (TypeScript, future EP-F) exposes tools to Claude Code and OpenCode through the MCP standard.

## ADR-003 — Pure Go, single binary, no cgo
`ukar-core` builds with `CGO_ENABLED=0`. This setting compiles a single binary for each OS (`darwin/amd64`, `darwin/arm64`, macOS universal, `windows/amd64`, `linux/amd64`, `linux/arm64`). Components that need native code run out-of-process.

## ADR-004 — Local inference through Ollama; no external embeddings
Embeddings and high-token low-complexity tasks run on local Ollama (`embeddinggemma` 768d, `llama3.2`, `gpt-oss`). Domain ports (`Embedder`, `LocalInference`) abstract these models. Ollama manages GPU use per OS and falls back to CPU automatically. No data leaves the host. Ukar does not call external embedding APIs.

## ADR-005 — Postgres + pgvector; local equals production
Postgres with pgvector (`vector(768)`) stores state and vectors. It replaces SQLite and Vectra. Ukar ships as a local MCP server. A local Podman Postgres instance with a persistent volume acts as production for now. Managed cloud Postgres (GCP or AWS) is a future cost-aware option. `ukar-core` stays DSN-agnostic.

## ADR-006 — Container runtime: Podman (not Docker)
The local container runtime is Podman because of licensing. Parallel agent isolation uses git worktrees. Integration tests use `testcontainers-go`, which connects directly to the Podman socket.

## ADR-007 — Repository and git flow: Azure DevOps only (superseded by ADR-014)
ADR-014 supersedes this decision. Previously, the project used an Azure DevOps remote and a `feature → dev → staging → main` branch flow.

## ADR-008 — Governance: gate-based kanban and worktree teammates
Do not write code without a card. The card lifecycle is `backlog → grooming → ready → doing → review → tested → done`. Each card needs a scope document and at least two acceptance criteria. Each phase requires quality gates adapted to Go (`build`, `vet`, `test`). Named Sonnet teammates work in parallel inside git worktrees. The orchestrator grooms, reviews, and integrates changes. Record quality gates and decisions with evidence.

## ADR-009 — TLA+ through vendored `tla2tools.jar` + JRE (superseded by ADR-012)
ADR-012 supersedes this decision. Previously, formal model-checking (TLC) ran the vendored `vendor/tla2tools.jar` (Java TLC2) through `scripts/tlc.sh`. This setup required only a JRE (Temurin or OpenJDK 21). `tlc.sh` checked `PATH`, then `JAVA_HOME`, then Homebrew OpenJDK. The earlier Rust `tla-checker`/`tla-mcp` stayed opt-in (`--with-rust-tla`) because of instability. The vendored jar avoided external downloads and produced deterministic results.

## ADR-010 — Session workspace binding by cwd (multi-tenant)
`ukar-core` runs as one shared instance. Launch `cwd` sets the active workspace for a session. The MCP proxy calls `workspace.resolve-path` (longest directory prefix) and sends the `X-Ukar-Workspace` header. `ukar-core` scopes kanban, epic, sprint, board, and card operations per request through factories. This header sets the home workspace of the request, not a cross-workspace override (no CD-616 auth). If the header is absent, `ukar-core` uses the default `UKAR_WORKSPACE_ID`. EP-066 (CD-689/690) completes this model. Open a session inside a project folder to use that workspace. Run `kanban_workspace-reassign` to update items with the wrong workspace.

## ADR-011 — Worktree base directory: `.ukar/worktrees`
Previously, `worktree.manage` defaulted to `.ukar/worktrees` when `WORKTREE_BASE_PATH` had no value (CD-1237). `cardtask.dispatch` defaulted to `.ukar/worktrees`. Swarm also kept a separate in-memory tracker instead of using `WorktreeProvisioningService`. Those three sources of truth disagreed on active worktrees. Now `.ukar/worktrees` is the single default (`worktree.DefaultBaseDir`), matching the ukar-to-ukar rename (CD-1013). Swarm's `WorktreeProvisioner` uses the shared `WorktreeProvisioningService` through `ProvisionOnBranch`. This keeps branch-name selection inside swarm. Both `swarm.status` and `worktree.manage listActive` now read the same worktree set.

## ADR-012 — TLA+ through the `tlc-rs` binary (supersedes ADR-009)
Ukar runs all TLA+ checks with `tlc-rs`, a Rust port of TLC 2.19 (MIT, no Java, no external crates). `formal-spec.tlc-run` runs the model checker. `validate` and `analyze` run the parse check (`--tlcrs-sany`). The adapter `internal/infra/tlcrs` implements the domain port `formalspec.ModelChecker`. Ukar resolves the binary from `UKAR_TLC_RS_BIN` first, then `PATH`. Code must pin the binary version. If the engine is missing, Ukar returns HTTP 424 and never skips silently. This change removes the vendored jar, `scripts/tlc.sh`, and the Rust `tla-checker`. Evidence (CD-TLC-RS-NATIVE): on repository specs, `tlc-rs` matches Java TLC 2.19 exit codes, broken invariants, and state counts. On large models, `tlc-rs` runs slower (model `m2b`: 5 min 17 s versus 3 min 3 s). `internal/infra/tlcrs/testdata/parity_golden.json` stores the golden results.

## ADR-013 — Native Go Streamable HTTP MCP and Go/TS ToolPolicy parity
`ukar-core` serves Streamable HTTP MCP endpoints natively at `/mcp/<profile>` across nine profiles (`all`, `code`, `core`, `data`, `infra`, `kanban`, `security`, `system`, `workspace`). At build time, `ukar-mcp` exports `internal/infra/mcphttp/catalog/tool-catalog.json` via `npm run export-catalog`. `ukar-core` embeds that catalog with `//go:embed`. Go (`internal/domain/mcppolicy`) and TypeScript (`ukar-mcp/src/policy`) keep identical classification rules and output budgets. Clients that reject dots in tool names can pass `?tool_style=underscore`. Postgres API keys authenticate remote callers (such as agents over Tailscale). `ukar-mcp` remains available as a stdio fallback and catalog generator.

## ADR-014 — Multi-Harness OS, Linux-kernel `N`/`N-1` release governance, and GitHub Releases (supersedes ADR-007)
Ukar compiles reference configurations for six harnesses (`antigravity`, `claude-code`, `codex`, `cursor`, `grok`, `opencode`) from canonical templates in `scripts/lib/harness-templates.js` and `tool-catalog.json`. Generated files never inject a global `UKAR_WORKSPACE_ID` or personal home directory paths. Release governance follows a Linux-kernel branch model with an `N`/`N-1` sliding support window (`release/vX.Y`). Tags are immutable: fix CI or release defects with a new patch tag rather than moving an existing tag. Before any push to `main` or `release/*`, `release.preflight` and `release.push` enforce clean-tree state, `leak_guard` privacy checks, `.ukar/release-policy.yaml`, and optional `Author != Judge` `git patch-id --stable` stack verification. GitHub Actions runs `.github/workflows/ci.yml` on pushes/PRs and `.github/workflows/release.yml` on `v*` tags to build multi-OS archives, `ukar-harnesses-<version>.tar.gz`, and `SHA256SUMS`.

## ADR-015 — Anti-hallucination failed-attempt ledger and bounded post-compaction resume
Repeated failures and context compaction cause agents to repeat dead-end approaches. Ukar persists failed execution attempts in PostgreSQL (`context_failed_attempts`, migration `0167`) with normalized SHA-256 fingerprints (`approach` and `error_summary`). `context.failed-attempt-record` counts repeats scoped by `card_id` when set, or by `session_id` when `card_id` is empty. At `repeat_count >= 2`, it sets `loop_detected: true` and returns a warning. `context.compact-resume` builds a deterministic post-compaction summary capped at `<= 400` tokens (`<= 1600` bytes, UTF-8 safe) that preserves the active goal, next step, decisions, and `DO_NOT_REPEAT` dead ends. All six compiled harness trees direct agents to call these tools after compaction.

## ADR-016 — Native-subagent default swarm, multi-workspace isolation, and dual-mode external worker factories
Audit of Ukar `v1.13.0` (`CD-AGENTS-SWARM-REVIEW-01`) identified these defects in the swarm and `agents-per-domain` control plane:
- `NormalizeRuntimeKind("")` (`internal/domain/swarm/runtime.go:46-50`) defaults to `opencode`. `StartWorkerWith` (`internal/app/swarm/worker_start.go:63-71`) starts an external backend even when no prompt is supplied.
- `handleStart` (`internal/infra/httpapi/kanban/swarm_json.go:48-88`) discards the provisioned worktree directory and returns only `{"status":"started"}` (line `87`).
- `cmd/ukar-core/register_kanban.go:367-415` and `cmd/ukar-core/register_swarm.go:30-136` bind `swarmRepoPath` and `workspaceID` at daemon boot rather than resolving the request workspace.
- `SwarmObservabilityHandlers` (`cmd/ukar-core/register_kanban.go:413`) wires directly to `opencodeSupervisor` and `opencodeAdapter` instead of `swarmRouter`.
- `swarmacp.Supervisor` (`internal/infra/swarmacp/supervisor.go:178`) invokes `grok agent serve --bind <addr> --secret <token>` and probes HTTP `GET /health` (`internal/infra/swarmacp/supervisor.go:248-263`). Live probing of `grok 2.0.21` failed in `598 ms` with: ``Error: `grok agent serve` needs the native build of grok, but `grok agent stdio` works on this build``.
- LaunchAgent daemons run with minimal `PATH`. External CLIs in standard user directories (such as Homebrew or `~/.local/bin`) report as missing unless the binary resolver searches both `PATH` and standard user bin directories.
- `agent.launch-domain` (`internal/infra/httpapi/agents/ops_extended.go:218-262`) is a stub with a hardcoded model allowlist (`agentOpsAllowedModels`, lines `22-26`). `SpawnForCapability` (`internal/app/agentregistry/scheduler.go:61-90`) persists phantom `http://localhost:9000` rows in `agent_instances`.
- `SquadHandlers` (`internal/infra/httpapi/agents/squad.go:12-182`) keeps squads in memory with no `workspace_id` scoping.

A controlled Parabok campaign (`swarm-multi-factory`, verified with `ukar-cli plugin doctor --plugin parabok`) measured four hypotheses:

| Hypothesis | Description | `startup_ms` (lower) | `dual_auth_coverage` (higher) | `zero_extra_runtime_deps` | `stream_events_parsed` | `worktree_isolation_pass` | `loc_complexity` (lower) | Frontier |
|---|---|---:|---:|---:|---:|---:|---:|---|
| `H0` (`4e0369c5e15a`) | Current baseline (`opencode` default, boot-CWD pin, `grok agent serve` fails) | 598 | 25 | 1 | 0 | 0 | 650 | dominated |
| `H1` (`19258836e677`) | Unified CLI and ACP `stdio` driver (`grok agent stdio` + `agy acp --stdio`) | 3226 | 75 | 1 | 4 | 1 | 188 | on frontier |
| `H2` (`62bf772eefb0`) | Pure-Go xAI Responses API and Gemini `generateContent` adapters (`CGO_ENABLED=0`) | 1 (local mock) | 50 | 1 | 0 | 1 | 113 | on frontier |
| `H3` (`a74c4c50b36a`) | Synthesized hybrid dual-mode `WorkerFactory` + `RuntimeNative` default | 3226 | 100 | 1 | 4 | 1 | 399 | on frontier |

Live ACP `stdio` JSON-RPC 2.0 `initialize` handshakes succeeded on both local binaries without external API keys:
- `grok agent stdio` (`grok 2.0.21`): `2928 ms`, `3` valid JSON-RPC 2.0 lines parsed, `protocolVersion: 1`, `agentCapabilities.loadSession: true`.
- `agy acp --stdio` (`agy 1.6.2`): `3523 ms`, `1` valid JSON-RPC 2.0 line parsed, `protocolVersion: 1`, `mcpCapabilities.http: true`, `sessionCapabilities` (`resume`, `close`, `load`, `list`, `additionalDirectories`, `fork`).

Note: `grok -p ... --output-format stream-json` was repeatedly canceled by the host runner during this experiment. The ACP `stdio` transport is the primary verified local protocol.

**Decision (`H3`):**
1. Add `RuntimeNative` (`"native"`, alias `"native-subagent"`) as the default when `swarm.start` omits `runtime` and `prompt`. Return `{ status, workerId, runId, runtime, workspaceId, branch, worktreePath, agentProfile?, workerBrief }`.
2. Resolve `GitRoot` and `Directory` per request from `workspace_id` / `X-Ukar-Workspace` (fail-closed; no daemon boot-CWD fallback). Wire `SwarmObservabilityHandlers` to `swarmRouter`.
3. Add a dual-mode `WorkerFactory` port starting with `native`, `grok`, and `gemini` (extensible to `claude`, `codex`, `opencode`):
   - **Local Auth mode:** ACP `stdio` (preferred) or headless CLI reusing the local signed-in session. Search `PATH` plus standard user bin directories.
   - **API Key mode:** Pure-Go xAI Responses API (remote MCP) and Gemini API clients connected to `/mcp/v1/stream` with ephemeral `ukar_bot_*` bearer tokens scoped to one `(workspace_id, worker_id, card_task_id)`. Store API keys strictly in the OS keyring (`shared.MaskedValue` in UI/logs), preserving ADR-003 (`CGO_ENABLED=0`, no Python or Node embedded in `ukar-core`).
4. Add a `Workers & Factories` panel in `ukar-web` and `ukar-cli provider <list|configure|test|revoke>`. They probe local auth status, store write-only API keys, and assign factories per workspace and role. This enables multi-factory `Author != Judge` audits.
5. Persist `squad_*` in PostgreSQL scoped by `workspace_id`. Return a native profile brief from `agent.spawn` without phantom `localhost:9000` rows when no external executor is configured. Mark `agent.launch-domain` and `agent.spawn-adk` as deprecated. Keep `opencode`, `acp`, `cli`, and `remote` opt-in.

## ADR-017 — Compact `UAP/1` escaped TSV wire format and remote API-key A2A authentication
Large multi-bot squads generate high internal A2A token volume. Aggregate inspection of `156` real `agent_inbox` payloads (without reading content) showed `919` avg bytes (`p50=629`, `p95=2678`), with `6` messages containing `|` (`3.8%`), `44` containing `=` (`28.2%`), `54` containing `\n` (`34.6%`), and **`0` containing `\t` (`0.0%`)**. Additionally, remote Tailscale HTTPS bots cannot call `agent.credential-bootstrap` because it requires local UDS `peercred` or mTLS, causing `HTTP 403` under default `UKAR_A2A_ENFORCE=enforce`.

A Parabok campaign (`a2a-compact-remote`) measured five hypotheses over a realistic coordination corpus including `|`, `=`, `\n`, `\t`, and spoofed sender fields:

| Hypothesis | Description | `tokens_per_msg` (lower) | `bytes_per_msg` (lower) | `savings_pct_vs_h0` | `roundtrip_exact_pct` | `trust_spoof_blocked_pct` | `loc_complexity` (lower) | Status |
|---|---|---:|---:|---:|---:|---:|---:|---|
| `H0` (`ed303151ea99`) | Pretty JSON `MessageEnvelope` + `ASD-STE100` prose | 177.1 | 473.2 | 0.0% | 100.0% | 100.0% | 0 | frontier |
| `H1` (`7143edcdf996`) | Raw pipe-delimited `RLP/1` (no escape, no `ws`, client `v=yes`) | 74.1 | 186.4 | 58.2% | 50.0% | 0.0% | 35 | **rejected** |
| `H2` (`6d0db7d6e2f3`) | Minified JSON with short keys and server-stamped identity | 116.5 | 215.8 | 34.2% | 100.0% | 100.0% | 55 | frontier |
| `H3` (`af221457c92b`) | Hardened `UAP/1` escaped pipe with server-stamped identity | 83.1 | 198.4 | 53.1% | 100.0% | 100.0% | 120 | dominated by `H4` |
| `H4` (`7fe5d3b7b5a6`) | Hardened `UAP/1` escaped positional TSV with server-stamped identity | 57.5 | 167.8 | 67.5% | 100.0% | 100.0% | 65 | **winner (frontier)** |

**Decision (`H4`):**
1. Add a pure-domain `UAP/1` escaped positional TSV codec (`internal/domain/agentregistry/compact_wire.go`) with `10` fixed columns: `UAP/1\tTYPE\tws\tid\tfrom\tv\tref\tev\tblk\tnext`. Escape `\\`, `\t`, `\n`, and `\r`. Reject raw newlines, wrong column counts, invalid types, invalid flags, and unknown escape sequences.
2. Stamp `ws`, `id`, `from`, and `v=0` (or `v=1` only when backed by server-verified HMAC/verdict) strictly on the server. Treat sender claims from other agents as unverified hypotheses. Keep `ASD-STE100` for human-facing messages.
3. Add optional `compact` body input and `format: "compact"` output to `agent.send` and `agent.inbox-drain` with full backward compatibility for existing JSON/prose callers.
4. For remote HTTPS callers authenticated with a scoped `mcp_api_key` (no UDS `peercred`), allow `announce`, `iam`, `send`, and `inbox-drain` when `claims.AllowsWorkspace(ws)` holds and bind each `(ws, alias)` to its owning `key_id`. Cross-workspace or cross-key alias claims return `HTTP 403` under `UKAR_A2A_ENFORCE=enforce`. Local UDS/mTLS enforcement stays unchanged.
5. Note: `UAP/1` optimizes coordination traffic (`ACK`, `READY`, `BLOCK`, `HANDOFF`, `VERDICT`, `STATUS`). Long root-cause notes stay in `context.failed-attempt-record`, `cardtask`, or verdict records referenced through `ref`.

## ADR-018 — Ontology-enforced deterministic workflow and zero-opt-in governance
An audit of `v1.15.1` found that UKAR holds a rich DomainMap (`17,282` entities, `4,070` relations) and Ontology (`637` nodes, `588` edges, `42` quarantined), yet key governance checks remain optional or bypassed at runtime:
1. `cardSvcFactory` leaves `ScopeDocFreshness`, `ReviewFreshness`, and `OntologyGate` as `nil` for non-default workspaces.
2. `CheckCardCompleteness` inspects only manual `[RULE:...]` tags in card criteria and never resolves symbols from the real `git diff`.
3. `EnrichAntagonistRequest` and `GovernanceService.WithToolIntegrity` are unwired in production paths.
4. Agents can self-waive via `metadata.formal_drift_waived` (`IsWritablePath` allows all `metadata.*`), `kanban.gate-skip`, or `MoveForced` (which bypasses playbook and ontology gates along with review freshness).
5. `file.*` write endpoints enforce no server-side `doing`-card gate, leaving remote clients without local hooks unrestricted.
6. Static `orphan-entity` reports false positives on Go interface dispatch (for example `ontologyBridge.EmitCardOntology`).

**Model check (`spec/ontology_workflow_enforcement.spock`):**
Spock verified `7/7` models (`safe_all_ws`: `6,984` distinct states, depth `14`, `33,296` generated in `0.01 s`; zero deadlock). Every injected bug model violated its expected property:

| Model | Injected defect | Violated property | States | Depth |
|---|---|---|---:|---:|
| `safe_all_ws` | none | ok | 6,984 | 14 |
| `bug_file_write_no_doing` | `BUG_FILE_WRITE_WITHOUT_DOING` | `invariant(no_code_write_without_doing)` | 10 | 2 |
| `bug_author_self_waive` | `BUG_AUTHOR_SELF_WAIVE` | `invariant(no_author_self_waive)` | 81 | 6 |
| `bug_optin_only` | `BUG_OPTIN_ONLY_RULES` | `step_property(review_gate_enforced)` | 44 | 5 |
| `bug_secondary_ws` | `BUG_SECONDARY_WS_SKIPS_ONTO` | `step_property(review_gate_enforced)` | 66 | 5 |
| `bug_move_forced` | `BUG_MOVE_FORCED_SKIPS_ONTO` | `step_property(review_gate_enforced)` | 44 | 5 |
| `bug_clear_drift_blind` | `BUG_CLEAR_DRIFT_WITHOUT_JUDGE` | `step_property(done_gate_enforced)` | 3,085 | 10 |

**Decision:**
Adopt a three-layer enforcement model across all workspaces:
1. **Layer 1 — Hard deterministic gates (`ukar-core`):** Wire `ScopeDocFreshness`, `ReviewFreshness`, `OntologyGate`, and `WithToolIntegrity` in every workspace factory. Require a card in `doing` on server-side `file.*` code writes (keeping governance and vault docs writable). Block agent edits to reserved governance metadata (`formal_drift_waived`, `playbook_strict`, `risk_tier`). Restrict `MoveForced` to skip only `ReviewFreshness`. Enforce `Author != Judge` on `gate-skip`, drift waivers, and `ClearCardDrift`.
2. **Layer 2 — Active graph & formal proof:** Run `ResolveBusinessImpact` automatically at `grooming -> ready` and `cardtask_decompose` to attach critical rules and risk tier without manual opt-in. Run diff-scoped `ResolveBusinessImpact` and `CheckSemanticConformance` at `doing -> review`. Short-circuit LLM ontology mining when target hashes match. Connect `EnrichAntagonistRequest` to adversarial reviews.
3. **Layer 3 — High-precision blocking boundary:** Block transitions only on high-precision rules (`ddd-layering`, `contract-has-implementor`, diff-scoped `onto-rules-enforced-and-verified`). Fix Go interface-dispatch resolution in DomainMap before making `orphan-entity` a hard blocker. Keep thin prompt kernels (`<= 150` tokens) as behavioral defaults, not governance gates.
