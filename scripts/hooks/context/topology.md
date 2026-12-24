## MCP servers (route by domain; tool-search loads schemas on demand)
- ukar-kanban — board/work-items: kanban_*, cardtask_*, sidetask_*, swarm_* · workflow oracle: kanban_next-step
- ukar-workspace — lifecycle/memory/session/metrics: workspace_*, context_*, workspace_kb-*/tip-*, qa_*, token_*, roadmap_*, reflexion
- ukar-system — execution/ops: pty_*, system_bash + system_bash-*, bash-analyze, healthcheck, bootstrap
- ukar-code — codebase: domainmap_*, vault_*, sdd_*, formal-spec_*, lsp_*, file_*, handoff_*, worktree_*, config_*
- ukar-data — data/RAG: rag_*, rag_oracle-*, typed json/yaml/toml/xml accessors, context_ownership/rag
- ukar-infra — infra/deploy: iac_*, deploy_*, terraform_*, gate_*, pipeline_*, azure-pr/pipeline/board, gcp-*, ibom_*, recovery-mode_*

- ukar-security — rbac_*
Unknown tool/workflow → rag_oracle-search domain="tools|workflows|governance".

## Problem-solving (when stuck, or when a problem repeats)

Use this order: workspace_kb-search, then workspace_tip-search, then rag_oracle-search. Then implement. If you learn something new, add a draft with workspace_kb-add.
