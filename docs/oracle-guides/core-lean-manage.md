title: "kanban.manage and cardtask.manage — Consolidated lean dispatchers for ukar-core-lean"
namespace: oracle
domain: tools
tags: [kanban, cardtask, manage, core-lean, consolidated]
related_tools: [kanban.manage, cardtask.manage, ontology.manage]
search_phrases:
  - "How do I use kanban.manage or cardtask.manage in ukar-core-lean"
  - "Consolidated lean MCP tools for kanban and cardtask"
  - "Dispatch board sprint card and task actions through one tool"

## core-lean-manage
### overview
The **`ukar-core-lean`** MCP profile exposes compact tools. These tools use an `action` field to reduce schema size in token-limited sessions.

### kanban-manage
**kanban.manage** runs board, sprint, epic, card, and gate operations through one tool schema. Pass an `action` field, action-specific parameters, and an explicit `workspace_id`.

### cardtask-manage
**cardtask.manage** runs `create`, `get`, `list`, `move`, `update`, `decompose`, `dispatch`, `validate`, and `integrate` operations for CardTasks. It uses one consolidated schema. Pass `workspace_id` explicitly when the MCP host runs outside a workspace root.

## core-lean-manage-parameters
- `action` (string, required): Operation name.
- `workspace_id` (string, required outside a workspace root): Target workspace.

## core-lean-manage-example
```json
{ "action": "list", "workspace_id": "ukar-mcp-go" }
```

## core-lean-manage-errors
- `400`: Unknown action or missing required field.
- `403`: Missing or unauthorized workspace.

## core-lean-manage-antipatterns
- Do not omit `workspace_id` when stdio MCP runs outside a registered workspace directory.
