title: "kanban.sprint-orphan-scan — Scan workspace for orphaned cards and reassign them to the SP-ORPHAN sprint"
namespace: oracle
domain: tools
tags: [kanban, sprint, orphan, scan, reassign]
related_tools: [kanban.sprint-orphan-scan, kanban.sprint-create, kanban.sprint-get, kanban.sprint-activate, kanban.sprint-close, kanban.sprint-cancel, kanban.sprint-list, kanban.sprint-backlog, kanban.sprint-update, kanban.sprint-swap, kanban.sprint-replan, kanban.sprint-metrics]
search_phrases:
  - "How do I find kanban cards without a valid sprint"
  - "Scan for orphaned sprint_id in kb_cards"
  - "Reassign cards with deleted sprints to a sentinel sprint"
  - "Run kanban sprint orphan scan in my workspace"

## kanban-sprint-orphan-scan
**kanban.sprint-orphan-scan** checks the current workspace for orphan `kb_cards` records. An orphan card has a `sprint_id` that points to a missing sprint. The tool creates the sentinel sprint `SP-ORPHAN` if it does not exist. Then it moves all orphan cards to `SP-ORPHAN`. The operation is idempotent. Later runs do not move extra cards.

## kanban-sprint-orphan-scan-parameters
- **No parameters**. The tool `inputSchema` is an empty object (`{}`). The server automatically scopes the scan to the request workspace. The endpoint ignores payload fields.

## kanban-sprint-orphan-scan-example
```bash
curl -X POST http://<host>/tools/kanban.sprint-orphan-scan \
  -H "Content-Type: application/json" \
  -d '{}'
```

Expected response:
- HTTP status **200 OK**.
- An empty JSON object `{}` or a short success response. The source does not define the exact body.

## kanban-sprint-orphan-scan-errors
The source code defines no explicit error responses for this endpoint. The framework returns generic HTTP error codes for failures such as a missing workspace or internal server error.

## kanban-sprint-orphan-scan-antipatterns
- Do not send parameters. The tool accepts no input, so payload fields do nothing.
- Do not expect a detailed list of moved cards. The endpoint does not guarantee that response body.
- Do not run this tool in the wrong workspace context. It updates only the request workspace.
