Generate and persist a structured Ukar handoff document.

$ARGUMENTS (optional, space-separated key=value):
- workspace_id=<id>  (default: UKAR)
- done_card_limit=<n>  (default: 10)
- no_checkpoint  (skip context-checkpoint)

## Steps

1. Unless no_checkpoint flag: call mcp__ukar-kanban__context_checkpoint with current session ID.

2. Call mcp__ukar-kanban__kanban_board-wip (workspace_id from $ARGUMENTS or UKAR).

3. Call mcp__ukar-kanban__workspace-bash: git log --oneline -15 to get recent commits.

3b. Call mcp__ukar-kanban__workspace-bash: git log @{u}..HEAD --oneline 2>/dev/null || echo "no upstream"
    - If output is non-empty and not "no upstream": include a section **Unpushed commits** listing them
    - If empty or "no upstream": omit the section (or show "none")


4. Build markdown summary with 5 sections:
   - Status do Board (doing/blocked/review cards + cards fechados nesta sessao, up to done_card_limit)
   - Git / ADO (branch atual, commits recentes, PRs abertos)
   - Decisoes tecnicas (decisoes arquiteturais/implementacao desta sessao)
   - Proximos passos sugeridos (proximos cards/tasks/blockers)
   - Contexto adicional (contexto nao obvio que a proxima sessao precisa saber)

5. Resolve session ID: call mcp__ukar-kanban__context_session-list with workspace_id; use most recent open session ID.

6. Call mcp__ukar-code__handoff_generate:
   - session_id: from step 5
   - content: markdown summary from step 4
   - collect_state: true
   - workspace_root: /Users/alice/Documents/DevLabs/typescript/ukar

7. Print the returned handoff id prominently followed by the 5-section summary:
   Handoff salvo: <id>
   <summary>

## Notes

- Arquivo salvo em .ukar/handoffs/<session-id>-<unix-ms>.json (canônico; .ukar é legado)
- Para retomar: /resume-handoff <id> ou /resume-handoff (usa o mais recente)
- Usa apenas ukar-code/ukar-kanban MCP tools -- sem dependencia do UKAR plugin
