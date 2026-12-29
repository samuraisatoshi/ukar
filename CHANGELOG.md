# Changelog

This file lists all notable changes to Ukar.

## [1.21.0] - 2026-12-29

Minor release adding BYO remote PostgreSQL support (`local`, `neon`, `supabase`, `aiven`, `railway`, `custom`), multi-machine workspace host path bindings, an offline `ukar-cli db` setup CLI, installer remote-DB presets, and optional Split DB mode (`EP-REMOTE-DB-01`).

### Added
- Add formal Spock model `spec/remote_postgres_byo.spock` (`6/6` models passed) and stdlib-only `internal/domain/remotedb` with provider presets (`local`, `neon`, `supabase`, `aiven`, `railway`, `custom`), fail-closed remote TLS validation, transaction pooler detection (`:6543` / `-pooler.`), inline secret rejection, and credential masking (`CD-REMOTEDB-01`).
- Add remote-safe `BuildPoolConfig`, `RunMigrationsWithConfig` (`UKAR_PG_DIRECT_DSN`), `SimpleProtocol` for transaction poolers, `search_path=public,extensions`, default remote `MaxConns=5`, and `PreflightExtensions` (`vector`, `pg_trgm`) in `internal/infra/postgres` (`CD-REMOTEDB-02`).
- Add migration `0171_workspace_host_bindings`, local YAML overlay `~/.ukar/local-bindings.yaml`, host-scoped resolution in `PgWorkspaceRepo`, and remote unified DB branch guard in `domainmap.analyze` (`CD-REMOTEDB-03`).
- Add atomic `0600` `~/.ukar/env` writer (`db_config_writer.go`), offline `ukar-cli db presets|status|configure|bind-workspace|validate`, `ukar-install` remote DB flags, automatic local Postgres skip in shell/PowerShell installers, rich `GET /tools/healthcheck` PG probe, Oracle guide `docs/oracle-guides/remote-postgres-byo.md`, and `INSTALL_LLM.md` update (`CD-REMOTEDB-04`).
- Add optional Split DB mode via `UKAR_INDEX_PG_DSN` separating the remote control pool (Kanban, Roadmap, Ontology, KB, Tips, A2A, workspaces, ICG) from the local index pool (DomainMap AST, relations, `pgvector` embeddings, Oracle embeddings) (`CD-REMOTEDB-05`).

### Changed
- Register `context remotedb` in `internal/archtest/contexts.txt` and keep `domainmap_branch_guard.go` self-contained without cross-domain imports.
- Bump MCP server, embedded tool catalog, harness README, and web UI package versions to `1.21.0`.

## [1.20.0] - 2026-12-28

Minor release adding native multi-protocol AI provider support (Antigravity, Grok Build, Grok Bot, OpenCode, and Ollama Cloud), heterogeneous per-role `(provider, model)` routing, an offline pre-boot configuration CLI, live workspace-free `ai-config.*` MCP tools, and an Oracle configuration guide (`CD-AI-PROVIDER-MULTIPROTO-01`).

### Added
- Add native non-OpenAI provider kinds in `internal/domain/inference` and `internal/infra/inference`: `ollama_cloud`, `xai_responses`, `opencode_zen`, `gemini_api`, and `cli_headless` (supporting Antigravity, Grok Build, Grok Bot, OpenCode with API key, and Ollama Cloud).
- Add hardware-aware AI provider detection and interactive/flag-driven selection in `ukar-install`, shell/PowerShell installers, and `scripts/lib/ai-provider.sh`, including the repeatable `--role <role>=<provider>:<model>[,think=true|false][,num_ctx=N]` flag.
- Add shared atomic `ai-providers.yaml` writer (`internal/infra/inference/config_writer.go`) and `~/.ukar/env` (`0600`) secret storage helper that rejects inline `api_key` values.
- Add offline pre-boot CLI `ukar-cli ai providers|status|configure|set-role|set-provider|set-key|validate` (including `--json` batch mode and `--api-key-stdin`).
- Add four live workspace-free HTTP and MCP tools (`ai-config.get`, `ai-config.set-role`, `ai-config.set-provider`, `ai-config.validate`) under `ukar-code` (catalog `1.20.0`, `461` tools in `all`).
- Add Oracle guide `docs/oracle-guides/ai-provider-configuration.md` with English and Portuguese search phrases.

### Changed
- Resolve each canonical role independently to its own `(provider, model)` in `select.go`, `summary.go`, and `probe.go` without clobbering global `UKAR_AI_PROVIDER` or `OLLAMA_URL` pins.
- Extend `GET /tools/healthcheck` to probe every active configured provider and check local Ollama only when an active role uses it.
- Update `INSTALL_LLM.md` Step 5 with autonomous LLM-agent heterogeneous multi-provider setup commands.
- Bump MCP server, embedded tool catalog, harness README, and web UI package versions to `1.20.0`.

## [1.19.3] - 2026-12-28

Patch release fixing all five PostgreSQL schema, foreign-key, and identity defects when importing exported workspaces into a fresh database (`#17`), adding sanitized HTTP `422` diagnostics, refreshing the GitHub Wiki Home header and links, and optimizing CI runs.

### Fixed
- Omit explicit JSON `null` values on `NOT NULL DEFAULT` and identity columns during `workspace.import` so PostgreSQL applies schema defaults (`SQLSTATE 23502`).
- Null out nullable foreign keys referencing `embeddings` (for example, `dm_entities.embedding_id`) on both export and import when `include_embeddings` is `false` (`SQLSTATE 23503`).
- Emit `OVERRIDING SYSTEM VALUE` for `GENERATED ALWAYS AS IDENTITY` columns (for example, `env_snapshots.seq`) and keep post-load sequence synchronization (`SQLSTATE 428C9`).
- Run `SET CONSTRAINTS ALL DEFERRED` and topologically sort export/import tables using only non-deferrable foreign keys (`env_configs` before `env_snapshots`), load nullable non-deferrable self-referential foreign keys in two passes (`icg_entities.parent_id`), and rewrite nullable `workspaces` foreign keys.
- Export referenced lookup catalog rows (with recursive ancestor closure for self-referential catalogs and `TableEntry.Catalog = true`) before workspace tables and upsert them with `ON CONFLICT DO NOTHING` on import (`SQLSTATE 23503`).
- Return sanitized `ErrImportLoadFailed` HTTP `422` diagnostics (`table`, `row`, `sqlstate`, `constraint`, `column`) instead of opaque HTTP `500` responses.
- Add the Ukar banner, project intro, Old Tupi / *Nheengatu* origin, and logo breakdown to `docs/Home.md`, remove the self-referential Wiki line and broken `/Bootstrap` link, and rewrite leading-slash Wiki page links in `scripts/sync-wiki.sh`.

### Changed
- Optimize `.github/workflows/ci.yml` with `concurrency` cancellation, Go/npm caching, and docs-only pull request skip guards in `harness-and-mcp` and `go-core` (keeping `public-hygiene` and pushes to `main`/`release/**` full).
- Bump MCP server, embedded tool catalog, harness README, and web UI package versions to `1.19.3`.

## [1.19.2] - 2026-12-28

Patch release shipping `AGPL-3.0-only` + Commercial Dual Licensing across all multi-OS release tarballs and npm manifests, editorial documentation with animated demos, and an idempotent GitHub Wiki sync helper.

### Added
- Add `scripts/sync-wiki.sh` (with `--dry-run`) to stage top-level `docs/*.md` pages, rewrite asset and repository links, generate `_Sidebar.md`, and publish to `ukar.wiki.git` once the GitHub Wiki is initialized.

### Changed
- Bundle `AGPL-3.0-only` `LICENSE` and `COMMERCIAL-LICENSE.md` in all `v1.19.2` release archives and update `packaging/package-npm.sh` plus all seven `@ukar/*` npm package manifests from `UNLICENSED` to `AGPL-3.0-only`.
- Carry editorial `README.md`, `README.pt-BR.md`, animated demos (`docs/assets/ukar-deterministic-gates.gif`, `docs/assets/ukar-swarm-factory.gif`), and new deep-dive chapters (`docs/Ontology-Memory-and-Drift.md`, `docs/Comparison-pstack.md`, `docs/Software-Factory-Swarm.md`, `docs/Configuration.md`) into release packaging.
- Bump MCP server, embedded tool catalog, harness README, and web UI package versions to `1.19.2`.

## [1.19.1] - 2026-12-28

Patch release completing workspace portability documentation, Oracle guide coverage, autonomous LLM-agent bootstrap, and multi-OS release packaging (`EP-WS-PORTABILITY-01`, `EP-AI-CONFIG-01`).

### Added
- Add `docs/Workspace-Portability.md` and `docs/oracle-guides/workspace-portability.md` (indexed with zero schema violations; covers `workspace.export` and `workspace.import`), plus cross-references in `docs/Workspaces.md`, `docs/Home.md`, and `docs/oracle-guides/workspace.md`.

### Changed
- Update `scripts/package.sh` to cross-compile and bundle `bin/ukar-cli`, `config/ai-providers.yaml`, and `docs/Workspace-Portability.md` in every release archive.
- Rewrite `INSTALL_LLM.md` as a deterministic autonomous LLM-agent bootstrap and upgrade guide (multi-harness registration, `config/ai-providers.yaml`, mandatory `oracle.reindex` + `oracle.consult` verification, and optional zero-extract `.tipiti` import).
- Update `scripts/install-service.js` to propagate `TIPITI_BIN` and `UKAR_AI_PROVIDERS_PATH`, and update `packaging/dist-readme.md.tmpl`.

## [1.19.0] - 2026-12-27

Config-driven AI providers with fail-closed role models (`EP-AI-CONFIG-01`) and zero-extract cross-machine workspace export and import over Tipiti and NFSv3 (`EP-WS-PORTABILITY-01`).

### Added
- Add `spec/ai_provider_config_gate.spock`, `config/ai-providers.yaml`, `internal/domain/inference`, `internal/infra/inference`, and `internal/archtest/no_hardcoded_models_test.go` for config-driven AI provider selection and fail-closed role models (`CD-AICFG-01..04`).
- Add `spec/workspace_portability.spock`, `internal/domain/portability`, `internal/app/portability`, `internal/infra/tipiti` (including pure-Go ONC-RPC/MOUNT/NFSv3 client `nfs3_client.go` over `tipiti mount --serve-only`), and `internal/infra/postgres/portability_{export,import}.go` for streaming workspace export into `.tipiti` archives and zero-extract import directly into PostgreSQL (`CD-WSP-01..04`).
- Add `POST /tools/workspace.export` and `POST /tools/workspace.import` (plus `/api/workspace/{export,import}`), MCP tools `workspace.export` and `workspace.import` (catalog `1.19.0`, `680` tools), `ukar-cli workspace export|import`, and `tipiti` + NFSv3 readiness probe in `GET /tools/healthcheck`.

### Changed
- Remove hardcoded local model literals across inference, Ollama, doc summary, reflexion, and antagonist wiring in favor of `ai-providers.yaml` role resolution (`EP-AI-CONFIG-01`).
- Add `workspace.import` to workspace-free tool lists in `internal/infra/httpapi/workspace_free_tools.go` and `ukar-mcp/src/workspaceGuard.ts` so target machines can import workspaces before registering them.
- Ignore runtime `.ukar/commands/candidates/` staging files in `.gitignore`.

## [1.18.0] - 2026-12-26

Deterministic ontology edge verification, non-regressing bootstrap, and quarantine edge lifecycle cascade (`EP-ONTO-EDGE-VERIFICATION-01`).

### Added
- Add `spec/ontology_edge_verification.spock` proving non-regressing bootstrap, evidence-backed verification, quarantine isolation, and reject edge deprecation (`59/59` Z3 obligations, `6/6` symbolic models).
- Add pure `EdgeVerificationService` (`internal/app/ontology/edge_verifier.go`) verifying `code_entity` targets against batched `dm_entities` content hashes and `dm_entity_roles`, and `tla_spec`/`vault_doc` targets against workspace-confined SHA-256 hashes, with `dry_run` support and fail-closed quarantine/role/missing rules.
- Add `pgOntologyEdgeEvidenceAdapter` (`cmd/ukar-core/ontology_edge_evidence_adapter.go`) with symlink-confined `HashWorkspaceFile`, `POST /tools/ontology.edges-verify`, and MCP tool `ontology.edges-verify` (catalog `1.18.0`, `678` tools).
- Add `Service.GetEdge` in `internal/app/ontology/service.go`.

### Changed
- Update `DeterministicBootstrapper` (`internal/app/ontology/bootstrapper.go`) to preserve existing non-proposed node statuses, owners, curation metadata, and curated/verified edge statuses, `TargetHash`, and provenance across re-runs, and never revive edges on deprecated nodes.
- Extend `QuarantinePromotionService` (`internal/app/ontology/quarantine_promotion.go`) to cascade `Reject` and merge-`Promote` outgoing edges to `deprecated`, and optionally trigger immediate verification on standard `Promote`.
- Extend `DetectHashDrift` (`internal/domain/ontology/drift_detector.go`) to cover `realized_by` edges alongside `enforced_by` and `verified_by`.

## [1.17.0] - 2026-12-25

Core operational hardening, formal specification, and deterministic test suite release (`EP-CORE-OPS-HARDENING-01`).

### Added
- Add `spec/core_ops_hardening.spock` proving workspace relocation and review-stale gate auto-resolution safety invariants (Z3 induction and `7/7` symbolic checks).
- Add `workspace.relocate` endpoint (`internal/app/workspace/relocate.go`, `internal/infra/httpapi/workspace/relocate.go`, MCP tool) and optional `directory` support on `workspace.update` with directory conflict and `gitRoot` validation while preserving metadata and `vault_rel`.
- Add `daemon` probe to `GET /tools/healthcheck` reporting `pid`, `version`, and symlink-resolved executable path, warning on `dev` builds, `/dist/` binaries, or `UKAR_EXPECTED_BIN` mismatch.
- Add minimal self-contained TLA+ fixture under `internal/infra/httpapi/vault/testdata/simple_counter/`.

### Changed
- Preserve existing metadata, `vault_rel`, and language fields on idempotent exact-ID `workspace.register` calls.
- Auto-pass pending `review-stale:*` gates when `CheckFreshness` confirms their artifact is refreshed after card start (`internal/app/kanban/review_gate_freshness.go`).
- Retry HTTP `405` responses as `GET` with flat query parameters in `ukar-cli` `callRaw`.
- Enforce `IdentityGate` (`X-Ukar-Identity-Secret`) on roster-verified actors in `newVerifiedActorResolver`.
- Add `relocate` and `waive` to `MUTATION_VERBS` in `ukar-mcp/src/policy/classes.ts` (classified as `other`, matching the non-receipt tool policy) and remove unused optional `actor` fields from `kanban.gate-skip` and `kanban.card-waive-formal-drift`.

### Fixed
- Inject deterministic `alwaysErrInference` in `internal/infra/httpapi` grooming tests so `go test -short` finishes cleanly without spawning `claude` CLI.
- Update `internal/infra/httpapi/vault` formal-spec tests to use the self-contained `simple_counter` fixture instead of removed `CD-669` paths.

## [1.16.1] - 2026-12-25

Patch release closing the non-blocking follow-ups from the `v1.16.0` independent audit and curating all `42` quarantined ontology nodes in `ukar` (`CD-ONTO-WF-07`).

### Added
- Expose `kanban.card-waive-formal-drift` and optional `actor` on `kanban.gate-skip` in `ukar-mcp/src/tools/kanban.ts` with synced embedded catalog (`1.16.1`).
- Add migration `0170_ontology_mine_hashes` and `internal/infra/postgres/pg_ontology_mine_hash_store.go`, wired into `MiningService` in `cmd/ukar-core/register_code.go` so module content hashes survive restarts without polluting ontology capability nodes.

### Changed
- Harden `KanbanHandlers.resolveVerifiedActor` (`cmd/ukar-core/kanban_parity.go`, `internal/infra/httpapi/kanban/lifecycle.go`) to resolve actors strictly from authenticated API-key claims or live roster session entries with zero unverified header or body fallback in production.
- Curate all `42` `proposed` ontology nodes in workspace `ukar` (`41` promoted, `1` rejected: `CAP-MOD-UKAR-MCP-STUBS`, `0` remaining in quarantine).

## [1.16.0] - 2026-12-25

Minor release implementing **ADR-018** (`EP-ONTO-WORKFLOW-01`): ontology-enforced deterministic workflow across all workspaces, zero opt-in diff-driven ontology checks, anti-self-waive `Author != Judge` enforcement, server-side `doing`-card file write gates, and Go interface-dispatch `orphan-entity` resolution.

### Added
- Add formal model `spec/ontology_workflow_enforcement.spock` (`7/7` models passed; `safe_all_ws` verified `6,984` distinct states at depth `14` with zero deadlock) and **ADR-018** in `docs/Decisions.md` (`CD-ONTO-WF-01`).
- Add `cmd/ukar-core/kanban_parity.go` wiring `ScopeDocFreshness`, `ReviewFreshness`, `OntologyGate`, `OntologyWorkflow`, and `WithToolIntegrity` equally for every workspace (`CD-ONTO-WF-02`).
- Expose `sender_session` on `ukar-mcp` `agent.send` and regenerate `internal/infra/mcphttp/catalog/tool-catalog.json` (`CD-ONTO-WF-02`).
- Add `OntologyWorkflowPort` (`internal/app/kanban/card_service_ontology_workflow.go` and `cmd/ukar-core/ontology_workflow_adapter.go`) running automatic scope impact on `grooming -> ready` and `cardtask_decompose`, and diff-scoped ontology and high-precision conformance checks on `doing -> review` without manual `[RULE:...]` opt-in (`CD-ONTO-WF-03`).
- Add SHA-256 content-hash short-circuiting in `ontology.mine` (`internal/app/ontology/miner_service.go`, `llm_proposal_worker.go`, `cmd/ukar-core/ontology_llm_adapter.go`) to skip LLM calls for unchanged modules (`CD-ONTO-WF-03`).
- Add `doing_card_gate.go` in `FileManagerWriteHandlers` enforcing a server-side card in `doing` on `file.*` code writes while keeping workspace governance and vault documentation paths writable (`CD-ONTO-WF-05`).

### Changed
- Wire `EnrichAntagonistRequest` into `AntagonistHandlers` and `EpicAdversarialGateService` so active business rules, invariants, and constraints enrich adversarial reviews (`CD-ONTO-WF-04`).
- Protect reserved governance metadata keys (`formal_drift_waived`, `playbook_strict`, `risk_tier`, `derived_rule_refs`) in `kanban.IsWritablePath` (`CD-ONTO-WF-04`).
- Bound `MoveForced` to skip only `ReviewFreshness` while enforcing playbook, ontology completeness, and diff ontology gates (`CD-ONTO-WF-04`).
- Enforce `Author != Judge` (`kanban.ErrSelfWaiveForbidden`) in `GovernanceService.SkipGateWithActor`, `CardService.WaiveFormalDrift`, and `clearCardOntologyDrift` (`CD-ONTO-WF-04`).
- Extend `CheckCardCompleteness` and `ClearCardDrift` to evaluate `derived_rule_refs` and `rule_refs` alongside criterion tags (`CD-ONTO-WF-03`).

### Fixed
- Emit `go/types`-verified method-level `implements` relations in `internal/infra/extractor/typecheck_pass.go` and exclude methods on implementing receivers from `orphan-entity` in `internal/infra/postgres/pg_conformance_checker.go` (`CD-ONTO-WF-05`).

## [1.15.1] - 2026-12-25

Patch release embedding recurring methodology, Spock formal specs, and workspace KB/tips guidance directly into every MCP session, compiled harness, and `kanban.next-step` response (`CD-METHOD-KERNEL-01`).

### Changed
- Update `FRONTDOOR_INSTRUCTIONS` in `ukar-mcp/src/resources/frontdoor-kernel.ts` (staying within `<= 150` tokens) to instruct all MCP clients to load/search `workspace_kb` and `workspace_tip` and use think→plan→validate with Spock (`formal-spec_*`) before coding.
- Update `scripts/lib/harness-templates.js` and regenerate all six compiled harness reference trees (`catalog 1.15.1`).
- Add non-blocking `MethodologyHint` to `kanban.NextStep` in `internal/domain/kanban/governance.go` reminding agents to query `workspace_kb-search`/`workspace_tip-search` and suggesting a Spock formal spec when a card involves algorithms, FSMs, protocols, or concurrency.

## [1.15.0] - 2026-12-25

Minor release implementing **ADR-017** (`EP-A2A-COMPACT-REMOTE-01`): Parabok-validated `H4` compact `UAP/1` escaped positional TSV wire format (`-67.5%` tokens vs `ASD-STE100` prose), scoped remote `mcp_api_keys` A2A authentication under `UKAR_A2A_ENFORCE=enforce`, and exact `/` and `/web` SPA redirect fix.

### Added
- Add pure-domain `UAP/1` escaped positional TSV codec (`internal/domain/agentregistry/compact_wire.go`) with `10` fixed columns (`UAP/1\tTYPE\tws\tid\tfrom\tv\tref\tev\tblk\tnext`), deterministic `\\`/`\t`/`\n`/`\r` escaping, server-stamped `ws`/`id`/`from`/`v=0|1`, and strict fail-closed decoding (`CD-A2A-COMPACT-01`).
- Wire optional `compact` input and `format: "compact"` (`wire_line` / `compact_lines`) output into `agent.send` and `agent.inbox-drain` while keeping backward compatibility for legacy messages and `MessageEnvelope` JSON (`CD-A2A-COMPACT-02`).
- Add `APIKeyIdentityBinder` (`internal/infra/httpapi/agents/api_key_trust.go`) enabling remote Tailscale HTTPS bots authenticated with scoped `mcp_api_keys` to call `agent.roster-announce`, `agent.iam`, `agent.send`, and `agent.inbox-drain` under `UKAR_A2A_ENFORCE=enforce`, rejecting cross-workspace, cross-key alias hijacks, and local UDS credential hijacks with HTTP `403` (`CD-A2A-COMPACT-02`).
- Add `GET /web` redirect to `/web/` in `internal/infra/webui/spa_handler.go` and allow exact `/` and `/web` redirects in `internal/infra/httpapi/auth.go` (`CD-A2A-COMPACT-03`).

## [1.14.1] - 2026-12-25

Patch release closing the non-blocking LOW findings from the independent `v1.14.0` multi-factory swarm audit (`CD-SWARM-MF-07`).

### Fixed
- Replace unconditional `return true` local auth checks for `claude`, `opencode`, and `codex` in `internal/infra/workerfactory/probe.go` with fast read-only env and auth-file marker checks (plus testable `Prober.HomeDir` override).
- Fail closed in `XAIResponsesClient.RunTurn` and `GeminiAPIClient.RunTurn` when `gw.ServerURL` is set without `gw.BotToken`, and document why `GeminiAPIClient` never embeds `gw.BotToken` in `systemInstruction` prompt text.
- Fail closed in `SwarmService.StartWorkerWithResult` when `wsResolver` is configured and `opts.WorkspaceID` is empty, preventing fallback to the daemon boot provisioner.
- Extract backend `body.error` details and guard/disable all action buttons while `busy` in `ukar-web/src/views/view-providers.ts`.

## [1.14.0] - 2026-12-25

Minor release implementing **ADR-016** (`EP-MULTI-FACTORY-SWARM-01`): native-subagent default swarm, dynamic workspace isolation, dual-mode Grok and Gemini worker factories, OS keyring provider console, PostgreSQL-backed squads, and boundary LOW fixes.

### Added
- Add `RuntimeNative` (`native` / `native-subagent`) as default when `swarm.start` omits `runtime`, `prompt`, `providerId`, and `pool`, returning `worktreePath`, `branch`, `workspaceId`, `runtime`, and `workerBrief` (`CD-SWARM-MF-01`).
- Add dynamic per-request `workspace_id` -> `GitRoot` resolution for swarm worktrees (fail-closed; no boot-CWD fallback) and route `SwarmObservabilityHandlers` through `swarmRouter` (`CD-SWARM-MF-01`).
- Add `workerfactory` bounded context (`internal/domain/workerfactory`, `internal/infra/workerfactory`) with dual-mode routing (`native`, `grok`, `gemini`), `ResolveBinary` scanning `PATH` plus `/opt/homebrew/bin`, `/usr/local/bin`, and `~/.local/bin`, and pure-Go (`CGO_ENABLED=0`) xAI Responses and Gemini API clients for `/mcp/v1/stream` (`CD-SWARM-MF-02`).
- Add OS keyring API key store (`workerfactory:<id>:api_key`, write-only, masked with last-4 fingerprint), `provider.list|configure|test|revoke` HTTP endpoints, `ukar-cli provider` CLI (`--api-key-stdin`), and **`Workers & Factories`** view (`/providers`) in `ukar-web` (`CD-SWARM-MF-03`).
- Add migration `0168_worker_factory_and_squads` creating `worker_factory_routing` and `agent_squads`, wire `PgSquadRepo` with strict `workspace_id` isolation, and default `agent.spawn` to `mode: "native"` returning profile briefs without phantom `localhost:9000` rows (`CD-SWARM-MF-04`).

### Changed
- Default `swarmacp.Supervisor` to `TransportStdio` (`grok agent stdio` and `agy acp --stdio`) verified live in ADR-016 (`CD-SWARM-MF-02`).
- Mark `agent.launch-domain` and `agent.spawn-adk` responses with `deprecated: true` and migration guidance (`CD-SWARM-MF-04`).
- Update Oracle guides (`swarm-multi-runtime.md`, `domain-agents.md`), harness trees, and version metadata to `1.14.0` (`CD-SWARM-MF-06`).

### Fixed
- Close all 5 informational `LOW` items from the `v1.13.0` boundary re-audit in `scripts/lib/ukar-workspace-boundary.js`: bash `&>`/`&>>` redirects, `node -e --test`, `env -u/-C/-S` value flags, `--git-dir`, and a 15-second TTL cache for `resolveAllowedRoots` (`CD-SWARM-MF-05`).
- Fall back to standard user bin directories in `internal/infra/extplugin/runner.go` when LaunchAgent `PATH` omits installed plugins (`CD-SWARM-MF-02`).

### Compatibility and Rollback
- Adds migration `0168_worker_factory_and_squads` (additive, reversible via `.down.sql`). Roll back binary by re-pointing `bin/ukar-core` to `v1.13.0`.

## [1.13.0] - 2026-12-24

Minor release that enforces cross-workspace harness/Git boundaries (`EP-WS-BOUNDARY-01`) and introduces a generic external plugin contract consumer (`EP-PLUGIN-CONTRACT-01`).

### Security
- Block native `Write`, `Edit`, and mutating `Bash` `git`/`gh` commands targeting repositories outside the session workspace and its registered orchestrator/component group (`CD-WSBND-01`).
- Enforce an active-card ownership gate in `scripts/hooks/pre-push` so external agents cannot push uncarded commits into registered workspaces (`CD-WSBND-02`).
- Require explicit `--workspace` and verify `--repo` resolves to that exact workspace directory in `ukar-cli plugin sync` (`CD-PLUG-02`).

### Added
- Add generic `extplugin` bounded context (`internal/domain/extplugin`, `internal/infra/extplugin`), declarative `config/external-plugins.yaml` registry, and TTL-cached healthcheck probing (`CD-PLUG-01`).
- Add generic `ukar-cli plugin list|status|doctor|sync` commands with idempotent deduplication (`CD-PLUG-02`).
- Add declarative `--with-plugin` registration across all 6 harnesses in `scripts/register-all.js` and `docs/oracle-guides/external-plugins.md` (`CD-PLUG-03`).

### Changed
- Bump `ukar-mcp`, `ukar-web`, embedded MCP catalog, `harness/README.md`, `README.md`, and `docs/Roadmap.md` to `1.13.0` (`CD-PLUG-03`).

### Compatibility and Rollback
- Zero database migrations are added. Roll back by re-pointing the daemon binary to `v1.12.0`.

## [1.12.0] - 2026-12-24

Minor release that enforces zero-trust strict workspace isolation across MCP schemas, `ukar-core` handlers, PTY sessions, artifact refs, and global admin mutations (`EP-WS-ISOLATION-01`).

### Security
- Require explicit `workspace_id` on unpinned MCP `tools/list` schemas for scoped tools without implicit entity IDs, and reject conflicting workspace IDs across headers, query parameters, sessions, and arguments (`CD-WSISO-01`).
- Remove silent `UKAR_WORKSPACE_ID` daemon/handler defaults and `FILE_BASE_PATH` fallbacks when resolvers are wired (`CD-WSISO-02`).
- Remove `pty.session-*` from the workspace-free tool list and enforce caller workspace ownership on start, write, read, close, and list (`CD-WSISO-03`).
- Expose optional `workspace_id` on `ref.put` and `ref.read` MCP schemas and restrict `oracle.guide-factory-*` and `config.set`/`config.reset` mutations to admin API keys (`CD-WSISO-03`).

### Added
- Add adversarial multi-tenant E2E test suite verifying zero cross-workspace reads or writes between `client-a` and `client-b` (`CD-WSISO-04`).

### Changed
- Bump `ukar-mcp`, `ukar-web`, embedded MCP catalog, `harness/README.md`, `README.md`, and `docs/Roadmap.md` to `1.12.0` (`CD-WSISO-04`).

### Compatibility and Rollback
- Zero database migrations are added. Unpinned Streamable HTTP clients must pass explicit `workspace_id` on scoped tool calls. Roll back by re-pointing the daemon binary to `v1.11.3`.

## [1.11.3] - 2026-12-24

Patch release that removes remaining legacy traces and resets Git history to one clean orphan root commit (`CD-HYGIENE-ORPHAN-01`).

### Fixed
- Replace residual legacy domain fixtures in contract tests with `orders-api` (`CD-HYGIENE-ORPHAN-01`).
- Replace residual `BACK-END` and `client-portal` doc references with `acme-api` and `acme-web` (`CD-HYGIENE-ORPHAN-01`).
- Sanitize header comments in migration `0143_workspace_id_casing_restamp.up.sql` without changing SQL statements (`CD-HYGIENE-ORPHAN-01`).
- Extend `scripts/public-hygiene-gate.sh` to block additional legacy contract and workspace identifiers across all tracked files (`CD-HYGIENE-ORPHAN-01`).

### Changed
- Bump `ukar-mcp`, `ukar-web`, embedded MCP catalog, `harness/README.md`, `README.md`, and `docs/Roadmap.md` to `1.11.3` (`CD-HYGIENE-ORPHAN-01`).
- Establish a single clean orphan baseline commit on `main` and `release/v1.11` (`CD-HYGIENE-ORPHAN-01`).

### Compatibility and Rollback
- Zero database migrations are added. This release stays compatible with `v1.11.2`.
- Rollback binary `ukar-core-v1.11.2` stays under `~/.ukar/releases/`.

## [1.11.2] - 2026-12-24

Patch release that exposes `workspace_id` on scoped Streamable HTTP MCP tool schemas and resolves workspace entity IDs (`CD-MCP-WS-SCHEMA-01`).

### Fixed
- Add `internal/infra/mcphttp/workspace_schema.go` to inject optional `workspace_id` into Streamable HTTP `tools/list` schemas for non-workspace-free tools (`CD-MCP-WS-SCHEMA-01`).
- Strip undeclared `workspace_id` from forwarded JSON bodies after setting `X-Ukar-Workspace`, preserving strict `DisallowUnknownFields()` Go handlers (`CD-MCP-WS-SCHEMA-01`).
- Add `httpapi.ImplicitWorkspaceField` so the six workspace-entity mutation tools resolve `id` or `oldId` (`CD-MCP-WS-SCHEMA-01`).
- Enforce scoped API key RBAC case-insensitively on `id`, `oldId`, and `newId` across duplicate folded keys (`CD-MCP-WS-SCHEMA-01`).
- Add `workspace_id` to `context.session-finish`, `context.checkpoint`, `context.checkpoint-list`, `handoff.generate`, and `handoff.resume`, and mirror entity ID resolution in `ukar-mcp` (`CD-MCP-WS-SCHEMA-01`).

### Changed
- Bump `ukar-mcp`, `ukar-web`, embedded MCP catalog, `harness/README.md`, `README.md`, and `docs/Roadmap.md` to `1.11.2` (`CD-MCP-WS-SCHEMA-01`).

### Compatibility and Rollback
- Zero database migrations are added. This release stays compatible with `v1.11.1`.
- Rollback binary `ukar-core-v1.11.1` stays under `~/.ukar/releases/`.

## [1.11.1] - 2026-12-24

Patch release that stops absolute host paths in DomainMap records from leaking into ontology miners (`CD-ONTO-PATH-01`).

### Fixed
- Added `cmd/ukar-core/ontology_path_norm.go` to normalize `dm_entities.file` relative to workspace roots (including resolved symlinks and cross-platform separators/Windows drive case) and reject absolute, drive, UNC, and parent-traversal paths (`CD-ONTO-PATH-01`).
- Updated `ListDomainMapModules`, `ListSecurityRoleBindings`, `deriveModuleKey`, and `pgUnmappedModuleReader` (`ontology.mine`) to consume workspace-relative paths without changing `dm_entities.file` storage required by `file.edit-symbol` (`CD-ONTO-PATH-01`).
- Raised DomainMap row scan limits in `ListDomainMapModules` (`4000` to `20000`) and `pgUnmappedModuleReader` (`1500` to `5000`) so real workspace modules are not truncated (`CD-ONTO-PATH-01`).
- Added cross-platform unit tests in `cmd/ukar-core/ontology_path_norm_test.go` (`CD-ONTO-PATH-01`).

### Changed
- Bumped `ukar-mcp`, `ukar-web`, embedded MCP catalog, `harness/README.md`, `README.md`, and `docs/Roadmap.md` to `1.11.1` (`CD-ONTO-PATH-01`).

### Compatibility and Rollback
- Zero database migrations added; fully compatible with `v1.11.0`.
- Rollback binary `ukar-core-v1.11.0` stays under `~/.ukar/releases/`.

## [1.11.0] - 2026-12-24

Feature release that turns the domain ontology into a living source of knowledge with real brownfield mining, quarantined LLM extraction, and proactive agent briefs (`EP-ONTO-KNOWLEDGE-01`).

### Added
- Real ADR (`docs/Decisions.md`, `docs/adr/`, vault), formal spec (`.spock`, `.tla`), and DomainMap module/security-role miners in `ontology.bootstrap` with TBox-validated `verified_by`, `realized_by`, `enforced_by`, and `decomposes_into` edges (`CD-ONTO-KNOW-01`).
- `MiningService` and `POST /tools/ontology.mine` wired over `SelectCompleterOrNil` to mine unmapped modules into quarantine (`status=planned`, `metadata.quarantine=proposed`) with strict `file:line` citation allowlist checks (`CD-ONTO-KNOW-02`).
- `BriefService` and `POST /tools/ontology.brief` returning bounded `<= 500`-token briefs of rules, invariants, constraints, decisions, drift, and linked tests (`CD-ONTO-KNOW-03`).
- Automatic `ontology_brief` injection in `kanban.next-step` and `domain_knowledge` injection in `context.compact-resume` (keeping compact resume strictly within `<= 400` tokens) (`CD-ONTO-KNOW-03`).

### Changed
- Added `ontology.mine` and `ontology.brief` to `ukar-mcp`, `ontology.manage`, embedded catalog, and Go/TS `mcppolicy` (`mine` in `execVerbs`, `ontology_brief` in `RawTools`) (`CD-ONTO-KNOW-03`).
- Bumped `ukar-mcp`, `ukar-web`, embedded MCP catalog, `harness/README.md`, `README.md`, and `docs/Roadmap.md` to `1.11.0` (`CD-ONTO-KNOW-03`).

### Compatibility and Rollback
- Zero database migrations added; fully compatible with `v1.10.1`.
- Per the `N`/`N-1` EOL policy, `release/v1.10` stays active after `v1.11.0` cutover; rollback binary `ukar-core-v1.10.1` stays under `~/.ukar/releases/`.

## [1.10.1] - 2026-12-24

Patch release that replaces discontinued ACVC links and instructions with public Parabok (`CD-PARABOK-MIG-01`).

### Changed
- Updated `docs/Install.md`, `internal/infra/webui/guides/quick-setup-guide.html`, and `internal/infra/webui/guides/full-detailed-guide.html` to reference `samuraisatoshi/parabok`, `brew install samuraisatoshi/tap/parabok`, and `parabok mcp` (`CD-PARABOK-MIG-01`).
- Updated `.gitignore` to ignore `.parabok/` alongside `/.acvc/` (`CD-PARABOK-MIG-01`).
- Updated `internal/infra/webui/guides_handler_test.go` to verify Parabok links and confirm removed ACVC links stay absent (`CD-PARABOK-MIG-01`).
- Bumped `ukar-mcp`, `ukar-web`, embedded MCP catalog, compiled harness trees, `README.md`, and `docs/Roadmap.md` to `1.10.1` (`CD-PARABOK-MIG-01`).

## [1.10.0] - 2026-12-23

Feature release that hardens `.gitignore`, aligns Homebrew and winget packaging templates with GitHub Releases, prepares public repository hardening, and adds `Formula/ukar.rb` tap support (`EP-PUBLIC-BREW-01`).

### Added
- Defensive `.gitignore` entries for credentials (`.env`, `.env.*`, `*.pem`, `*.key`, `*.p12`, `*.pfx`) and OS/editor files (`Thumbs.db`, `/.vscode/`, `.idea/`, `*.swp`, `*~`). Tracked allowlists and `*.env.example` stay unignored (`CD-PUBBREW-01`).
- Defensive `.gitignore` entries for local agent/MCP configs (`.agents/`, `.gemini/`, `.mcp.json`, `opencode.json`, `.claude/settings.local.json`) and build/TLA+/SQLite temporary files (`CD-PUBBREW-01`).
- `Install via Homebrew` sections in `README.md` and `docs/Distribution.md` (`CD-PUBBREW-01`, `CD-PUBBREW-03`).
- `packaging/brew/ukar.rb.tmpl` template installing `ukar-core`, `ukar-migrate`, `ukar-install`, licenses, and compiled `harness/` trees with zero forbidden Homebrew tap constructs (`CD-PUBBREW-02`).
- `bash packaging/render_test.sh` check in `.github/workflows/ci.yml` and `.github/workflows/release.yml` (`CD-PUBBREW-02`).

### Changed
- Updated `packaging/brew/ukar-core.rb.tmpl`, `packaging/winget/`, `packaging/render.sh`, `packaging/render_test.sh`, and `Makefile` to use exact GitHub Releases asset names (`ukar-v<version>-<platform>`) and `LicenseRef-Ukar-MITNC-1.0` (`CD-PUBBREW-02`).
- Updated stale `v1.0.0` examples in `README.md` and bumped `ukar-mcp`, `ukar-web`, embedded MCP catalog, compiled harness trees, and `docs/Roadmap.md` to `1.10.0` (`CD-PUBBREW-01`, `CD-PUBBREW-03`).

### Compatibility and Rollback
- Zero database migrations added; fully compatible with `v1.9.0`.
- Per the `N`/`N-1` EOL policy, `release/v1.9` stays active after `v1.10.0` cutover; `release/v1.8` retires once `v1.10.0` is live.

## [1.9.0] - 2026-12-23

Feature release that adds governance parity to the `ukar-web` console and runs `ukar-web` tests and builds in GitHub Actions (`EP-WEB-CONSOLE-01`).

### Added
- Pure TypeScript governance API models, client (`GovernanceAPI`), TSV Blob download helper, and Node unit tests in `ukar-web/src/api/` (`CD-WEB-01`).
- `/governance` route, shield navigation icon, and responsive `view-governance.ts` Lit view exposing scoped MCP API keys (create with one-time copy, list, revoke), `Author != Judge` stack verification, one-click TSV decision trail export, and the bounded `<= 400`-token anti-loop compact resume panel with failure logging (`CD-WEB-02`).
- `Build and test ukar-web` step in `.github/workflows/ci.yml` and `.github/workflows/release.yml` verifying tests, TypeScript/Vite build, and neutral SPA placeholder preservation (`CD-WEB-03`).

### Changed
- Bumped `ukar-web`, `ukar-mcp`, embedded MCP catalog, and compiled harness trees to `1.9.0` and updated `docs/Roadmap.md` (`CD-WEB-03`).

### Compatibility and Rollback
- Zero database migrations added; fully compatible with `v1.8.0`.
- Per the `N`/`N-1` EOL policy, `release/v1.8` stays active after `v1.9.0` cutover; `release/v1.7` retires once `v1.9.0` is live.

## [1.8.0] - 2026-12-23

Feature release that automates cross-platform GitHub Release packaging with harness bundles and refreshes core architecture docs and ADRs (`EP-DIST-CI-01`).

### Added
- Automated `.github/workflows/release.yml` workflow triggered by `v*` tags and manual `workflow_dispatch` dry-runs, running full verification, cross-compiling all five OS/architecture targets, verifying `SHA256SUMS`, uploading workflow artifacts, and publishing GitHub Release assets idempotently (`CD-DIST-01`).
- Added `scripts/hooks/pre-push` and compiled `harness/` trees inside every per-OS release archive plus a standalone `ukar-harnesses-<version>.tar.gz` bundle covered by `SHA256SUMS` in `scripts/package.sh` (`CD-DIST-01`).
- Added `ADR-013` (native Go Streamable HTTP MCP and Go/TS `ToolPolicy` parity), `ADR-014` (Multi-Harness OS, Linux-kernel `N`/`N-1` governance, and GitHub Releases), and `ADR-015` (anti-hallucination failed-attempt ledger and bounded post-compaction resume) in `docs/Decisions.md` (`CD-DIST-02`).

### Changed
- Updated `docs/Roadmap.md`, `docs/Topology.md`, and `docs/Distribution.md` to reflect `v1.8.0`, six compiled harnesses, Tailscale remote HTTP MCP, and automated GitHub Releases; marked `ADR-007` superseded by `ADR-014` (`CD-DIST-02`).
- Bumped catalog, MCP server, and harness metadata to `1.8.0` (`CD-DIST-03`).

### Compatibility and Rollback
- Zero database migrations added; fully compatible with `v1.7.1`.
- Per the `N`/`N-1` EOL policy, `release/v1.7` stays active after `v1.8.0` cutover; `release/v1.6` retires once `v1.8.0` is live.

## [1.7.1] - 2026-12-23

Patch release resolving the two CI test and token-budget failures detected on `v1.7.0` (`CD-ANTILOOP-03`).

### Fixed
- Updated `cmd/ukar-core/register_mcphttp_test.go` core `tools/list` assertion from `25` to `27` to match the two new anti-loop tools.
- Tightened `buildThinFrontDoorSkill()` in `scripts/lib/harness-templates.js` so `ukar-frontdoor` stays under the `150`-token cap while preserving `context.compact-resume` and `context.failed-attempt-record` guidance.

## [1.7.0] - 2026-12-23

Feature release that adds the anti-hallucination failed-attempt ledger, loop detection, and bounded post-compaction resume across core, MCP, and all six harness trees (`EP-ANTILOOP-01`).

### Added
- Additive SQL migration `0167_failed_attempt_ledger` (`up` and `down`), pure-Go domain error fingerprinting, loop detection (`LoopDetectionThreshold = 2`), bounded `CompactResumePacket` (`<= 400` tokens), application service, and PostgreSQL repository (`CD-ANTILOOP-01`).
- `POST /tools/context.failed-attempt-record` and `POST /tools/context.compact-resume` endpoints in `ukar-core`, exposed in both `workspace` (`10` context tools) and `core` (`27` tools) MCP profiles with matching Go and TypeScript policy classes, updated `tool-budgets.json`, and updated embedded `tool-catalog.json` (`CD-ANTILOOP-02`).
- Anti-loop resume guidance wired into `scripts/lib/harness-templates.js`, `ukar://ukar-mode`, and all six compiled harness reference trees (`antigravity`, `claude-code`, `codex`, `cursor`, `grok`, `opencode`) (`CD-ANTILOOP-03`).

### Compatibility and Rollback
- Additive migration `0167_failed_attempt_ledger` runs forward cleanly; rollback binary stays available under `~/.ukar/releases/`.
- Per the `N`/`N-1` EOL policy, `release/v1.6` stays active after `v1.7.0` cutover; `release/v1.5` retires once `v1.7.0` is live.

## v1.6.1 (2026-12-23)

Patch release resolving the two live-surface findings from the `v1.6.0` cutover (`CD-RELGOV-06`).

### Fixed
- Batched blob reads in `secsurface` `GitTreeReader` via a single `git cat-file --batch` call with an in-memory OID cache so online `ukar-core preflight` finishes in seconds instead of timing out (`CD-RELGOV-06`).
- Added `resolveGHBinary()` fallback paths (`/opt/homebrew/bin/gh`, `/usr/local/bin/gh`, `/usr/bin/gh`) in `GHClient` so `github.repo-harden` finds `gh` under minimal `launchctl` `PATH` environments.
- Raised online `ukar-core preflight` HTTP timeout from `10s` to `30s`.
- Added `.ukar/security-surface/edge-auth.yaml` and `secsurface_ignore_checks` in `releasegov.Policy` with a hard invariant preventing any `leak-and-privacy` check from being ignored.

## v1.6.0 (2026-12-23)

Feature release that introduces deterministic release governance, native leak prevention inside `ukar-core`, gated GitHub PR and push tools, and shell anti-bypass enforcement (`EP-RELEASE-GOV-01`).

### Added
- Native Go `leak_guard` detector and always-on `config/security-surface/leak-and-privacy.yaml` pack checking secrets, Tailscale hostnames and CGNAT IPs, and personal local user paths without echoing raw values (`CD-RELGOV-01`).
- Exposed `security.surface-check` in the `security` MCP profile.
- Hexagonal `releasegov` bounded context (`internal/domain/releasegov`, `internal/app/releasegov`, `internal/infra/releasegov`, `internal/infra/httpapi/releasegov`) with `.ukar/release-policy.yaml` validation, Linux-kernel branch window checks, unified commit-range diff scanning, `POST /tools/release.preflight`, and `POST /tools/release.policy-check` (`CD-RELGOV-02`).
- Server-side fail-closed `release.push`, `github.pr-create`, `github.pr-merge`, and `github.repo-harden` returning HTTP `422` with the structured receipt when preflight blocks (`CD-RELGOV-03`).
- `ukar-core preflight` CLI with online dispatch and pure-Go offline fallback, `.ukar/release-policy.yaml` for Ukar, `scripts/hooks/pre-push` integration, and `shell.block-ungated-release-push` anti-bypass enforcement in `scripts/lib/ukar-policy.js` and `harness/` templates (`CD-RELGOV-04`).

### Compatibility and Rollback
- Zero database migrations required; fully backward-compatible with `v1.5.0`.
- Per the `N`/`N-1` EOL policy, `release/v1.5` (`v1.5.0`) stays active for rollback; `release/v1.4` retires after live `v1.6.0` cutover completes.

## v1.5.0 (2026-12-23)

Feature release that enables external remote agents (GrokBot, GeminiTasks, and remote harnesses) to connect securely over Tailscale HTTPS with scoped API keys, session binding, per-key rate limiting, structured audit logs, and remote-probe diagnostics.

### Added
- Session key binding (`Session.KeyID`, `CreateWithKey`, `GetIfAuthorized`, `DeleteIfAuthorized`) enforcing ownership across `POST`, `GET` SSE, and `DELETE /mcp/{profile}` (`CD-TNET-01`).
- Bare reverse-proxy hostname support in `ConsoleGuard` `ExtraHosts` (while keeping loopback names strictly pinned to the listen port and skipping loopback names in `ExtraHosts`).
- Bounded per-API-key token-bucket `RateLimiter` (`UKAR_MCP_RATE_LIMIT_RPM`, `UKAR_MCP_RATE_LIMIT_BURST`) returning HTTP `429` with `Retry-After` on `/mcp/{profile}` (`CD-TNET-02`).
- Redacted structured `mcp_audit` logging (`key_id`, `profile`, `http_method`, `rpc_method`, `tool`, `workspace_id`, `status`, `duration_ms`, `forwarded_host`, `host`; never logs `Authorization` or raw keys).
- CLI command `ukar-core remote-probe` checking `/health`, `initialize`, `tools/list`, and `DELETE` with key-prefix redaction and session cleanup (`CD-TNET-03`).
- Helper script `scripts/tailscale-serve.sh` (`--status`, `--enable`, `--disable`, `--dry-run`) and onboarding guide `docs/Remote-Tailscale-MCP.md`.
- Optional `?tool_style=underscore` (and `X-Ukar-Tool-Style: underscore`) Streamable HTTP mode for strict-regex clients such as Antigravity and Gemini (`CD-TNET-04`), with collision-free catalog mapping across all 9 profiles and 665 tools. `register-all.js` emits `?tool_style=underscore` automatically for Antigravity HTTP entries.

### Hardened
- Deep symlink resolution (`evalSymlinksDeep`) in `resolveStackRepoDir` rejecting nested nonexistent paths through symlinks outside `REPO_ROOT`.
- Nil service guard returning HTTP `503` in `handleDecisionTrailReport`.
- Request creation error checks, session cleanup on failure, and 512-byte detail truncation in `ukar-core remote-probe`.
- Capped `UKAR_MCP_RATE_LIMIT_BURST` to `rpm` when `burst > rpm` and rejected empty `KeyID` for non-admin API key claims.

### Compatibility and Rollback
- Zero database migrations required; fully backward-compatible with `v1.4.0`.
- Per the `N`/`N-1` EOL policy, `release/v1.4` (`v1.4.0`) stays active for rollback; `release/v1.3` retires after live `v1.5.0` cutover completes.

## v1.4.0 (2026-12-23)

Feature release that adds Cursor harness support, a canonical single-source multi-harness compiler with drift detection, and GitHub Actions CI enforcement.

### Added
- Cursor harness support (`cursor`) in `scripts/register-all.js` for stdio and Streamable HTTP transports plus the thin `ukar-frontdoor` skill (`6` harnesses total: `claude`, `codex`, `antigravity`, `opencode`, `cursor`, `grok`).
- `buildCursorUkarModeRule` in `scripts/lib/harness-templates.js` emitting Cursor `.mdc` frontmatter around `ukar://ukar-mode`.
- Canonical compiler `scripts/compile-harnesses.mjs` and unit tests `scripts/compile-harnesses.test.js` generating `19` deterministic reference files under `harness/` with `--check` drift detection (missing, extra, drifted, symlink, non-regular file, and executable mode checks).
- `harness-compile` and `harness-check` targets in `Makefile`.
- GitHub Actions workflow `.github/workflows/ci.yml` enforcing harness drift, compiler and registrar tests, `ukar-mcp` build and Vitest, catalog drift, Go `vet` and core tests, and `public-hygiene-gate.sh --strict`.

### Changed
- Exported `SPLIT_SERVERS`, `ALL_HARNESSES`, `toOpenCodeEntries`, `toAntigravityEntries`, and `toCodexTomlBlock` from `scripts/register-all.js` so the compiler reuses one source of truth.
- Documented all six harnesses, reference `harness/` trees, and drift commands in `docs/Multi-MCP.md`.

### Hardened
- Used `lstatSync` in `scripts/compile-harnesses.mjs` so symlinks and non-regular files report as drift in `--check` mode and are replaced safely on write without following targets outside `outDir`.
- Added missing-value guards to `parseFlags`, locale-independent code-point sorting, and `lastIndexOf("/mcp/")` parsing.
- Clarified in `harness/README.md` that `cursor/rules/ukar-mode.mdc` is reference only.

### Compatibility and Rollback
- Zero database migrations required; fully backward-compatible with `v1.3.0`.
- Maintenance branches `release/v1.0` (`v1.0.1`), `release/v1.1` (`v1.1.0`), `release/v1.2` (`v1.2.0`), and `release/v1.3` (`v1.3.0`) remain untouched for patch-only updates.

## v1.3.0 (2026-12-23)

Feature release that adds the compact `ukar-mode` task router, pre-PR `unslop`/`no-comments` gate, and a spreadsheet-safe TSV decision trail over Context Sessions.

### Added
- Static MCP resource `ukar://ukar-mode` and SDLC prompt `ukar-mode` (`8` prompts, `6` static resources) mapping all eight work types to playbooks, principles, and `ukar://worker-contract`.
- Atomic principles `minimize-reader-load` and `unslop` (`12` principles total) plus a `PRE-PR UNSLOP AND NO-COMMENTS GATE` section in `ukar://output-policy`.
- Pure Go TSV decision trail formatter (`SanitizeTSVCell` neutralizing tabs, newlines, and leading `=`, `+`, `-`, `@`), fail-closed `DecisionTrailService`, HTTP endpoint `POST /tools/context.decision-trail-report`, MCP tool `context.decision-trail-report`, and CLI command `ukar-core decision-trail [--raw]`.

### Changed
- Updated thin front-door skill template to reference `ukar://ukar-mode` (`531` chars / `133` tokens `<= 150`).

### Compatibility and Rollback
- Zero database migrations required; fully backward-compatible with `v1.2.0`.
- Maintenance branches `release/v1.0` (`v1.0.1`), `release/v1.1` (`v1.1.0`), and `release/v1.2` (`v1.2.0`) remain untouched for patch-only updates.

## v1.2.0 (2026-12-23)

Feature release that strengthens the immutable worker autonomy contract, exposes the shipping playbook, and adds a structural Author != Judge `git patch-id` stack verdict gate.

### Added
- Extended `WorkerContractHeader` with reversible autonomy inside scope and real-surface proof rules.
- Exposed `ukar://worker-contract` as a static MCP resource in stdio and the embedded Go catalog, plus the `shipping` playbook and `never-block-on-the-human` and `sequence-verifiable-units` atomic principles.
- Added additive migration `0166_stack_verdicts` (with reversible `down.sql`), pure Go `kanban.StackVerdict` domain invariants, PostgreSQL repository, HTTP/MCP tools (`kanban.patch-verdict-record`, `kanban.stack-verify`), and CLI command `ukar-core stack-verify`.

### Hardened
- Confined `kanban.stack-verify` `repo_dir` within `REPO_ROOT`, added `--no-ext-diff --no-textconv` to `git show`, rejected hyphen-prefixed refs, and trimmed git refs before use.
- Defaulted omitted `head` to `"HEAD"` across HTTP, MCP, and CLI paths.
- Kept the thin front-door skill template within 150 tokens (`135` tokens).

### Compatibility and Rollback
- Migration `0166_stack_verdicts` is additive and compatible with `v1.1.0`; `down.sql` reverses the schema if needed.
- Maintenance branches `release/v1.0` (`v1.0.1`) and `release/v1.1` (`v1.1.0`) remain untouched for patch-only updates.

## v1.1.0 (2026-12-23)

Feature release that adds a native Go Streamable HTTP MCP server, pure Go tool policy enforcement, and scoped PostgreSQL API keys.

### Added
- Native Go MCP `2025-03-26` Streamable HTTP server at `/mcp/{profile}` across all nine profiles, backed by a build-time embedded `tool-catalog.json` (`make mcp-catalog`).
- Pure Go `mcppolicy` domain and application service with in-process `artStore` reference capping and parity tests against the catalog.
- Persistent SHA-256-hashed PostgreSQL MCP API keys (migration `0165_mcp_api_keys`) with workspace/profile scoping, HTTP routes (`security.api-key-{create,list,revoke}`), and CLI commands (`ukar-core api-key create|list|revoke`).
- HTTP `MCPServerSpec` support in `swarmacp` worker sessions.
- `--transport http|stdio` support in `scripts/register-all.js` with tests.
- End-to-end tests with `@modelcontextprotocol/sdk` (`StreamableHTTPClientTransport`), harness `scripts/mcphttp-e2e-harness`, and Oracle guide `docs/oracle-guides/mcp-streamable-http.md`.

### Fixed and Hardened
- Restored six missing tool groups in `/mcp/all` (`429` → `454`) and fixed `core` profile `system.bash` and `healthcheck` dispatch routes.
- Enforced admin-only claims on API key management routes, restricted non-admin API keys to single-segment `/mcp/{profile}` paths, and rejected non-`Bearer` `Authorization` headers with HTTP `401`.
- Enforced fail-closed workspace authorization across `initialize`, `GET`, `prompts/get`, `resources/read`, and nested/case-insensitive `workspace_id`/`workspaceId` fields in consolidated tools.
- Added cross-profile session isolation, HTTP `404` on unknown/expired/cross-profile `Mcp-Session-Id`, and bounded `SessionStore` (2-hour TTL, 1024-session LRU cap).

### Compatibility and Rollback
- Keeps `stdio` MCP servers and `.opencode/plugins/ukar.ts` intact as fallback.
- Migration `0165_mcp_api_keys` is additive and includes a reversible `down.sql`.
- Maintenance branch `release/v1.0` remains pinned at `v1.0.1` (`3a49972`) for patch-only updates.

## v1.0.1 (2026-12-23)

Maintenance release that removes obsolete tooling and aligns version metadata across all packages.

### Removed
- Removed the obsolete `container-use` integration, `.container-use/` directory, `environment.manage` MCP tool (`all` profile: `430` → `429`), CLI `environment` command, and legacy Oracle guide. Kept `git worktree` provisioning and `environment.registry-*` intact.
- Removed the remaining legacy full-name references and strengthened `scripts/public-hygiene-gate.sh`.

### Fixed and Changed
- Updated `.gitignore` to track `.ukar/commands/` and `.ukar/skills/` so OpenCode symlinks resolve on a fresh clone.
- Synchronized version `1.0.1` across `ukar-mcp`, `ukar-web`, the MCP server version (`SERVER_VERSION`), and Go build metadata (`-X main.version=v1.0.1`).

## v1.0.0 (2026-12-22)

Initial public release of **Ukar** (`github.com/samuraisatoshi/ukar`), a governed software-engineering control plane.

### Core Platform and Architecture
- Single static Go core (`ukar-core`, `CGO_ENABLED=0`) with hexagonal architecture, DDD bounded contexts, and SOLID module boundaries.
- Thin TypeScript MCP layer (`ukar-mcp`) with 7 split domain profiles (`ukar-code`, `ukar-kanban`, `ukar-data`, `ukar-infra`, `ukar-workspace`, `ukar-system`, `ukar-security`) plus `ukar-core-lean`.
- PostgreSQL + pgvector persistence with automated migrations (`ukar-migrate`) and cross-platform installer (`ukar-install`).
- Vite + Lit web console SPA (`ukar-web`) embedded into `ukar-core` with dark/light/system themes and ontology explorer.

### Closed-Loop Domain Ontology and Hybrid GraphRAG
- TBox-validated domain ontology nodes and edges (`objective`, `problem`, `capability`, `business_rule`, `invariant`, `decision`, `constraint`).
- Kanban, DomainMap, and hybrid GraphRAG integration with delta index queue, quarantine promotion, and brownfield bootstrap.
- Dynamic per-request multi-workspace isolation with fail-closed validation and zero global workspace pins.

### SDLC Methodology and Formal Verification
- Compact MCP front-door instructions, 7 SDLC prompts, and on-demand resources (`ukar://agents`, `ukar://playbooks/{type}`, `ukar://principles/{id}`, `ukar://output-policy`).
- Attack-the-Premise failure gate (`PremiseGateThreshold = 2`) and cross-vendor antagonist routing across Magnitude, Ollama `noThink`, and optional `claude-cli`.
- Spock formal specifications in `spec/` and Lean4 ontology proofs in `formal/lean/` (`UkarOntology`).
- Real-surface verification scaffolder (`formal-spec.verify-scaffold`), negative mutation validator, and SHA-256 drift gate (`formal-spec.verify-drift`).

### Multi-Runtime Hybrid Swarm and Harness Integration
- Provider-agnostic `RuntimeRouter`, `BackendSupervisor`, and bounded `LocalPoolSemaphore` across `opencode`, `acp`, `cli`, and `remote`.
- Grok Build ACP driver, headless streaming CLI driver, Grok Cloud remote driver, and authenticated Streamable HTTP/SSE MCP Gateway (`/mcp/v1/stream`).
- Build-time multi-harness registrar (`scripts/register-all.js`) for Antigravity, Claude Code, Codex, OpenCode, and Grok Build.

### Documentation, Tooling, and Licensing
- 265 semantic Oracle tool usage guides in `docs/oracle-guides/` written in strict ASD-STE100 English (`oracle.audit`: 0 violations).
- Cross-platform release packages (`mac-apple-silicon`, `mac-intel`, `linux-x86_64`, `linux-arm64`, `windows`) with `SHA256SUMS` and `govulncheck` binary scanning.
- Ukar Permissive Source-Available License v1.0 (MITNC-1.0 Aligned) with mandatory attribution and Anthropic excluded-party clause (`LICENSE`, `NOTICE`).
