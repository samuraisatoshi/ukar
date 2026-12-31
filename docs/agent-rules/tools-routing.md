# Tool routing rules

## MCP servers by domain
- ukar-kanban: board and work items (kanban_*, cardtask_*, sidetask_*, swarm_*).
- ukar-workspace: lifecycle, memory, session and metrics (workspace_*, context_*, qa_*, token_*, roadmap_*, reflexion).
- ukar-system: execution and operations (pty_*, system_bash, system_bash-*, bash-analyze, healthcheck, bootstrap).
- ukar-code: the codebase (domainmap_*, vault_*, sdd_*, formal-spec_*, lsp_*, file_*, handoff_*, worktree_*, config_*).
- ukar-data: data and RAG (rag_*, rag_oracle-*, data_*, json_*, yaml_*, toml_*, xml_*, context_ownership).
- ukar-infra: infrastructure and deploy (iac_*, deploy_*, terraform_*, gate_*, pipeline_*, azure-pr, azure-pipeline, gcp-*, ibom_*, recovery-mode_*).
- ukar-security: access control (rbac_*).
Pick the server by domain. Then load the tool schemas on demand. The workflow oracle is kanban_next-step.

## Unknown tools
Never guess a tool name or its arguments. Run rag_oracle-search with domain="tools" first. If you are still lost, run oracle_consult.

## Search before you read
To find or understand code, search by context first. Then read.
Use domainmap_rag-search or domainmap_query. They return the fqn, the file and line, and the call graph. Use domainmap_where-is for a known FQN.
Then use file_read-section on a narrow range around the line.
Never use file_read on a whole source file only to locate code. It burns context.
Use rag_snippet with an id, an offset and a length to cut a slice of a known document.
Use file_read on a whole file only as a last resort, for example to rewrite a small file.
Before you write new code, run domainmap_query. If the code exists, extend it.
Read only the section or the resource that the current action needs.
On a complex or repeated problem, run workspace_kb-search and workspace_tip-search before you try.

## File editing
Prefer the Ukar tools to raw file and shell operations for managed resources.
Never edit a managed file with a shell interpreter, such as python3, sed -i, perl -i or ruby -i. The hook blocks it.
Use the typed Ukar tool for each file type:
- Code: file_edit-lines, file_edit-symbol and file_write-section.
- Terraform: the terraform_* tools.
- YAML: data-yaml-set.
- TOML: toml_set.
- JSON: the json_* tools.
- Markdown: vault_write-section for the vault, or file_write-section.
Bash generation with cat or tee and a heredoc stays allowed.
A file outside the workspace is not a managed file. Examples are the scratchpad and /tmp. The native tools work there.
The Ukar file tools also reach /tmp, /private/tmp and the OS temp folder, with no registration. Prefer them: they save tokens.
If a file tool refuses a temp path, the owner set UKAR_FILES_SCRATCH_ROOTS to off or to another list.
This exception does not cover a copy or a script that writes into the workspace. Use the Ukar tools for each file inside the workspace and its worktrees.
Never read a .md, .csv, .yaml, .env, .pem or .key file directly when a typed, vault or RAG tool exists. Use rag_snippet before you touch a .md file.

## Repeatable operations
Before you write a new shell script, run runbook_list and runbook_show. Reuse a workspace script or a runbook.
Register a repeated multi-step sequence with runbook_register, as type workspace-reusable. A throwaway recipe is type one-shot.
Run a runbook through system_bash-async. Poll with system_bash-status and read the log with system_bash-output.
Use system_bash for a short job that ends in seconds. Use system_bash-async for a long job, such as tests, builds and runbooks.
A large inline program in a heredoc triggers a warning. If the operation repeats, register a runbook.
Never start a long-running app from the agent session. Ask for a separate terminal.

## System tasks
For infrastructure or operations work that needs no card, use the sidetask_* tools. Examples are a reindex, a restart, a migration run and a domain map reset.
Run sidetask-list with category operational first. Check the failure analysis of failed tasks before you run again.
Then run sidetask-create, do the work, and run sidetask-close with the actual outcome.
Never load the full history at session start. Query by intent, when you need it.

## Collective episodic memory (optional MANS sidecar)
When MANS is enabled, follow the loop `context_pack` (with `include_precheck: true`) -> `episodic_precheck` -> act -> `context_failed-attempt-record` -> `episodic_quarantine-review`.
Start failed-attempt notes with exact symbols, flags, or error strings because MANS recall matches lexical tokens.
Stage unverified worker claims as quarantined; only measured, validated evidence promotes to observed facts.
Never put dynamic memory text into static system prompts. Keep it in tool outputs and initial task messages to protect KV caches.

## Stale manifests
Retire a stale service with deploy_manifest-retire. Give a reason, and run dry_run first.
Never remove only the graph entity of a stale service. The derivation makes it again while the manifest exists.
