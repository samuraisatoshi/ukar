# Multi-MCP split (EP-005)

`ukar-mcp` is the thin TypeScript MCP layer over `ukar-core`.
As `ukar-core` grew, one MCP server made tool selection harder for the LLM.
EP-005 split `ukar-mcp` into **focused profile servers** over the same codebase and `CoreClient`.
Each client sees only the tools relevant to its workspace.
EP-070 later split the original `kanban` profile into three profiles.
`kanban` covers boards and work items.
`workspace` covers lifecycle, memory, session, and metrics.
`system` covers execution and ops.

The single source of truth for profile mappings and live tool counts is `ukar-mcp/src/profiles.ts` (`SERVER_NAMES`, `PROFILE_TOOL_COUNTS`, `registerProfile`).
That file updates its count on almost every PR that adds a tool.
This page omits exact tool counts so numbers do not go stale.
To learn how to call one tool, see [Oracle](/Oracle).
`rag_oracle-search` indexes usage guides that generate from the live schema.

## Profiles

| Profile | Server | Role | Tool groups (`ukar-mcp/src/tools/*.ts`) |
|---|---|---|---|
| **code** | `ukar-code` | Codebase analysis, vault, agent-as-code | `domainmap`, `contract`, `vault` (+ `vault_navigation`), `sdd`, `formalspec`, `handoff`, `lsp`, `agentops`, `filemanager` (create/read/write/delete/move), `worktree`, `environment`, `envsnap`, `ukarconfig`, `agentregistry`, `agentsession`, `agentspawnadk`, `squad`, `azurecred`, `agenta2a`, `workspace_git_context` |
| **infra** | `ukar-infra` | IaC, deploy, pipelines, cloud | `iac`, `deploy`, `ibom`, `eventworkflow`, `terraform_hcl`, `pipeline`, `gate`, `gradle`, `tool_advisor`, `workspace_reset`, `recovery_mode`, `azurepr`, `gcptools`, `adoops`, `icg` |
| **data** | `ukar-data` | RAG, Oracle, typed file formats | `rag`, `fileformat_jyt` (json/yaml/toml), `fileformat_xp` (xml/plist), `context_ownership`, `context_rag`, `rag_oracle`, `rag_oracle_guidefactory`, `rag_contract`, `rag_lifecycle`, `rag_extended`, `data_csv`, `data_yaml_json` |
| **kanban** | `ukar-kanban` | Board and work items | `kanban` (board), `kanban_card`, `cardtask`, `kanban_intel`, `sidetask`, `kanban_agent_context` |
| **workspace** | `ukar-workspace` | Lifecycle, memory, session, metrics (moved from `kanban`, EP-070 W1) | `workspace_kb`, `workspace_tips`, `sessionqa`, `context_todo`, `tokenmetrics`, `roadmap`, `workspace_core`, `context_session`, `reflexion`, `workspace_usermodel`, `skilltelemetry`, `skillforge`, `runbookforge`, `memory` (`memory.audit`, `memory.index-rebuild`) |
| **system** | `ukar-system` | Execution and ops (moved from `kanban`, EP-070 W3) | `pty`, `workspace_bash_async`, `system`, `runbook` |
| **security** | `ukar-security` | RBAC | `security` |
| **all** | `ukar-mcp` | Backward compatibility: union of `code`, `infra`, and `data` (excludes `kanban`, `workspace`, `system`, and `security`) | All tool groups from `code`, `infra`, and `data` |

## Topology

`ukar-core` serves every profile natively over Streamable HTTP at `/mcp/{profile}` (`POST`, `GET` SSE, and `DELETE`).
The embedded catalog (`internal/infra/mcphttp/catalog/tool-catalog.json`) keeps TypeScript schemas as the single source of truth.
Run `make mcp-catalog` after any TypeScript tool change.
Use `node scripts/register-all.js --transport http` to point harnesses at `/mcp/{profile}`.
Use `--transport stdio` to keep the TypeScript `ukar-mcp` servers as fallback.
The MCP layer holds no business logic.
Native Go `ToolPolicy` enforces receipts, `brief` cuts, `if_hash` dedupe, and in-process `ref:*` storage on HTTP calls.
The legacy `all` profile includes all `code`, `infra`, and `data` groups with no missing registrations.

::: mermaid
graph TB
    CC["Claude Code / OpenCode"]
    CC -->|MCP stdio| CODE["ukar-code"]
    CC -->|MCP stdio| INFRA["ukar-infra"]
    CC -->|MCP stdio| DATA["ukar-data"]
    CC -->|MCP stdio| KANBAN["ukar-kanban"]
    CC -->|MCP stdio| WS["ukar-workspace"]
    CC -->|MCP stdio| SYS["ukar-system"]
    CC -->|MCP stdio| SEC["ukar-security"]
    CC -.->|or single server| ALL["ukar-mcp (all)"]
    CODE -->|HTTP UKAR_CORE_URL| CORE
    INFRA -->|HTTP| CORE
    DATA -->|HTTP| CORE
    KANBAN -->|HTTP| CORE
    WS -->|HTTP| CORE
    SYS -->|HTTP| CORE
    SEC -->|HTTP| CORE
    ALL -->|HTTP| CORE
    CORE["ukar-core (Go) :8080<br/>/tools/*"]
    CORE -->|pgx| PG[("Postgres + pgvector")]
    CORE -->|HTTP| OLL["Ollama"]
:::

## Choosing profiles

- **App and code repositories:** Register `ukar-code` for code graph navigation, file edits, and agent-as-code. Add `ukar-data` for semantic search.
- **Platform and infra repositories:** Register `ukar-infra` for IaC config, domains, drift, deploy pipelines, and gates.
- **Knowledge and retrieval:** Register `ukar-data`.
- **Project and team management:** Register `ukar-kanban` and `ukar-workspace`.
- **Ops and automation sessions:** Register `ukar-system`.
- **Combined `code`, `infra`, and `data`:** Register `ukar-mcp` or set `UKAR_MCP_PROFILE`.

Register only the profiles that a workspace needs.
Fewer tools improve tool selection.
That same goal motivates the Oracle (see [Oracle](/Oracle)).

## Official external plugins

- **Parabok (`parabok >= 1.1.0`, BSD-3-Clause)**: Official external hypothesis-exploration and Pareto-frontier plugin. Kept out-of-process to preserve clean license separation. Register alongside the 7 `ukar-*` servers using `node scripts/register-all.js --with-parabok` (stdio `parabok mcp`) or `--with-parabok=http --parabok-url http://127.0.0.1:6589/mcp` (Streamable HTTP sidecar via `parabok mcp --http 127.0.0.1:6589`). `GET /tools/healthcheck` reports its optional status under `plugins.parabok`.

## Routing reference

All servers share `UKAR_CORE_URL` and hold no secrets.
`ukar-core` holds credentials in its environment.
Check credentials with `credential_status` or `credential_test`, never raw values.
Tool names stay stable across all profiles.
A profile changes only which tools appear, never the tool contract.
If `SessionStart` injects a domain routing table, follow it.
Fall back to `rag_oracle-search query="<intent>" domain="tools"` for tools outside that table.

## Harness distribution and drift checks

`ukar` supports six harnesses: `claude`, `codex`, `antigravity`, `opencode`, `cursor`, and `grok`.
The `harness/` directory holds checked-in reference trees compiled from `internal/infra/mcphttp/catalog/tool-catalog.json` and `scripts/lib/harness-templates.js`.
`scripts/compile-harnesses.mjs` reuses the config formatters in `scripts/register-all.js` so there is one source of truth.

Run `make harness-compile` after a catalog or template change.
Run `make harness-check` to fail on missing, extra, drifted, or non-executable generated files.
CI runs this drift check and the registrar unit tests.
It also runs `ukar-mcp` tests, catalog drift checks, Go core tests, and `scripts/public-hygiene-gate.sh --strict`.

Use `node scripts/register-all.js --harness cursor --transport http` to install Cursor MCP entries and the thin `ukar-frontdoor` skill.
Use `--harness all` to update all six harnesses without removing unrelated MCP servers.
Generated harness files and registrar outputs never write `UKAR_WORKSPACE_ID` globally.
This keeps multi-workspace machines safe.

## Remote agents over Tailscale

To connect external remote agents (GrokBot, GeminiTasks, or remote harnesses) over Tailscale HTTPS with scoped API keys, see [Remote Tailscale MCP](/Remote-Tailscale-MCP).
