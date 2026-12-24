title: "kanban.workspace-reassign - Update workspace ID of kanban entities from source to target workspace"
namespace: oracle
domain: tools
tags: [kanban, workspace, reassign, epic, sprint, card]
related_tools: [kanban.card-create, kanban.card-move, kanban.card-assign, kanban.card-criteria-add, kanban.card-criteria-meet, kanban.card-git-state, kanban.card-depends-on, kanban.card-depends-on-remove, kanban.card-update, kanban.card-delete, kanban.card-assign-sprint, kanban.card-assign-epic, kanban.card-scope-doc, kanban.card-blocked-by, kanban.card-unblock, kanban.card-close, kanban.workspace-reassign]
search_phrases:
  - "How do I move epics, sprints, and cards from one workspace to another in Kanban?"
  - "Reassign the workspace of Kanban items atomically"
  - "Tool to update workspace IDs on Kanban entities"

## kanban-workspace-reassign
This tool updates the workspace ID on Kanban entities (epics, sprints, and cards) from a source workspace to a target workspace. The operation runs atomically. It returns the count of moved entities for each kind.

## kanban-workspace-reassign-parameters
| Parameter | Type | Required | Notes |
|---|---|---|---|
| `target_workspace_id` | string | yes | Target workspace ID for the moved items. |
| `source_workspace_id` | string (optional) | no | Source workspace ID. If omitted, the backend uses its default value. |
| `epic_ids` | array of strings | no | Optional list of epic IDs to update. |
| `sprint_ids` | array of strings | no | Optional list of sprint IDs to update. |
| `card_ids` | array of strings | no | Optional list of card IDs to update. |

## kanban-workspace-reassign-example
```bash
curl -X POST https://api.example.com/tools/kanban.workspace-reassign \
  -H "Content-Type: application/json" \
  -d '{
        "target_workspace_id": "ws-987",
        "source_workspace_id": "ws-123",
        "epic_ids": ["epic-1","epic-2"],
        "sprint_ids": ["sprint-5"],
        "card_ids": ["card-a","card-b","card-c"]
      }'
```

Expected response (JSON):

```json
{
  "epic_ids_moved": 2,
  "sprint_ids_moved": 1,
  "card_ids_moved": 3
}
```

## kanban-workspace-reassign-errors
The source code defines no custom error messages. Common backend errors:
- Missing `target_workspace_id`: validation rejects the request, usually with 400 Bad Request.
- Invalid or missing IDs: the backend can return 404 Not Found or 422 Unprocessable Entity.

## kanban-workspace-reassign-antipatterns
- Do not omit `target_workspace_id`. This field is mandatory. Validation fails without it.
- Do not pass empty lists for `epic_ids`, `sprint_ids`, or `card_ids`. Empty lists add noise and hide intent.
- Do not assume partial execution. The tool runs atomically. If any part fails, no change persists. Plan retries for atomic behavior.
