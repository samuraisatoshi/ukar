title: mcp routing guide
namespace: oracle
tags: [mcp, routing, server, ukar-kanban, ukar-workspace, ukar-system, ukar-code, ukar-data, ukar-infra, ukar-security, tool-discovery]
domain: patterns
search_phrases:
  - mcp routing server ukar-kanban ukar-workspace ukar-system ukar-code ukar-data ukar-infra
  - mcp tool discovery rag_oracle-search ToolSearch deferred schema InputValidationError
  - mcp which server to use kanban workspace system code data infra security


## mcp-routing
Ukar exposes tools through seven MCP servers configured in `~/.claude.json`. The proxy in `ukar-core` resolves the workspace from `cwd` and injects `X-Ukar-Workspace` on every request. Route tools by domain:
1. `ukar-kanban` (board and work items): `kanban_*`, `cardtask_*`, `sidetask_*`, `swarm_*`.
2. `ukar-workspace` (lifecycle, memory, session, metrics): `workspace_*`, `context_*`, `workspace_kb-*`, `workspace_tip-*`, `qa_*`, `token_*`, `roadmap_*`, `reflexion`.
3. `ukar-system` (execution and ops): `pty_*`, `system_bash*`, `bash-analyze`, `healthcheck`, `bootstrap`.
4. `ukar-code` (codebase and analysis): `domainmap_*`, `vault_*`, `sdd_*`, `formal-spec_*`, `lsp_*`, `file_*`, `handoff_*`, `worktree_*`, `config_*`, `agent_*`.
5. `ukar-data` (data and RAG): `rag_*`, `rag_oracle-*`, `rag_vault-*`, `data-json-*`, `data-yaml-*`, `toml_*`, `xml_*`, `plist_*`, `data_csv-query`, `context_ownership*`.
6. `ukar-infra` (infrastructure and deploy): `iac_*`, `deploy_*`, `terraform_*`, `gate_*`, `pipeline_*`, `azure-pr/pipeline/board/testplan*`, `gcp-*`, `ibom_*`, `recovery-mode_*`, `event-workflow_*`.
7. `ukar-security` (access control): `rbac_*`.

Mixing up servers shows no routing error, but it causes `InputValidationError` when you call the tool.

## mcp-routing-tool-discovery
To find the right tool for an intent, call `rag_oracle-search query="<intent>" domain="tools"` before guessing. Deferred tools (unloaded schemas) fail with `InputValidationError` on direct calls. Load the schema first with `ToolSearch query="select:<name>,<name2>"`. Key routing rules:
- Codebase file tools (`file_read`, `file_edit-lines`, `file_create`, `file_search`, `domainmap_where-is`, `lsp_goto-definition`) -> `ukar-code`.
- IaC tools (`iac_config-manage`, `iac_config-upsert`, `iac_domain-*`, `iac_drift-detect`, `iac_apply`) -> `ukar-infra`, not `ukar-code`.
- Oracle RAG tools (`rag_oracle-index`, `rag_oracle-search`, `rag_metadata-search`) -> `ukar-data`.
- Session context tools (`context_session-start`, `context_checkpoint`, `context_session-list`) -> `ukar-workspace`.
- Shell execution tools (`system_bash`, `pty_session-*`) -> `ukar-system`.

Memory aid: `kanban`=board, `workspace`=memory, `system`=shell, `code`=codebase, `data`=rag, `infra`=cloud, `security`=rbac.

## errors-mcp-routing
Common MCP routing errors:
- `InputValidationError` when calling a deferred tool without `ToolSearch`: call `ToolSearch query="select:<tool>"` to load the schema first.
- `405 Method Not Allowed` on `workspace.cloud-project.add` with a dot instead of a hyphen (`CD-1033`, fixed 2026-07-10): rebuild the bundle with `npx esbuild src/index-workspace.ts --bundle --platform=node --format=cjs --target=node20 --outfile=../mcp/ukar-workspace.js`, then restart Claude Code.
- Empty result or wrong workspace data: the proxy resolved the wrong workspace from `cwd`. Check with `workspace_info directory=<cwd>`.
- `ukar-core` offline (`healthcheck` returns 503): start it with `./dev/run.sh`. A restart drops the context session, so call `context_session-start` afterward.
