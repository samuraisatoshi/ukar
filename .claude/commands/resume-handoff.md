Resume context from an existing Ukar handoff document.

$ARGUMENTS: optional handoff ID. If omitted, uses the most recent automatically.

## Steps


1. Resolve and restore the handoff (workspace-scoped, server-side — no filename globbing):
   - If $ARGUMENTS is non-empty: call `mcp__ukar-code__handoff_resume` with `id=$ARGUMENTS`.
   - Otherwise: get the active workspaceId via `mcp__ukar-kanban__workspace_get-context`, then call `mcp__ukar-code__handoff_resume-latest` with `workspace_id=<that id>`. The server resolves the most recent handoff via the durable last-handoff pointer (directory-scan fallback) and returns its full content.
   - If `handoff.resume-latest` returns 404 ("no handoff found for workspace"): tell the user no prior handoff exists for this workspace and continue with a fresh session (do not fall back to other workspaces' handoffs).

2. Display the full restored handoff content:
   - Status do board na sessao anterior
   - Cards fechados
   - Decisoes tecnicas
   - Proximos passos sugeridos

3. Call `mcp__ukar-workspace__context_session-start`:
   - workspaceId: the active workspace
   - purpose: resumed from handoff <id>

4. Call `mcp__ukar-kanban__kanban_board-wip` to surface active doing/blocked cards.

5. Check for unpushed commits: `git log @{u}..HEAD --oneline 2>/dev/null || echo "no upstream"`
   - If commits are listed: display **⚠ WARNING — commits locais não publicados** with the list and suggest `git push`
   - If empty or "no upstream": skip silently

## Notes


- Handoff files live under `.ukar/handoffs/` (canonical). The durable per-workspace pointer is at `.ukar/handoffs/_latest/<workspace_id>.json`. `.ukar/handoffs` is legacy and must not be used.
- The handoff ID equals the filename without `.json` (e.g. `UKAR--20260529_014055_978-card-work-DEFAULT-open-1781061228977`).
- Resolution is server-side by `workspace_id` (stored inside each document), never by filename prefix — works even when the session id is a UUID.
- Uses only ukar-code/ukar-kanban/ukar-workspace MCP tools — no UKAR plugin dependency.
- Apos resumir: use `kanban_governance-validate` para verificar cards pendentes de acao.
