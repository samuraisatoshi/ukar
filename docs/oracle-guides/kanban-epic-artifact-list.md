title: "kanban.epic-artifact-list - list artifact files for an epic"
namespace: oracle
domain: tools
tags: [kanban, epic, artifact, list, ledger]
related_tools: [kanban.card-artifact-list, kanban.card-artifact-record]
search_phrases:
  - "Which files did a specific epic create"
  - "Get the list of artifact paths for a kanban epic"
  - "API to retrieve artifacts for an epic"
  - "How to list artifacts linked to an epic_id"

## kanban-epic-artifact-list
This endpoint exposes **POST /tools/kanban.epic-artifact-list**.
It returns the list of file paths (artifacts) linked to one epic inside a workspace.
The handler decodes the JSON payload and checks that `epic_id` exists.
It resolves the workspace from `workspace_id`, then `X-Ukar-Workspace`, then the boot workspace ID (`bootWorkspaceID`).
The handler calls `LedgerService.ListByEpic` and returns HTTP 200 with a JSON string array.
Validation errors return HTTP 400. Internal service failures return HTTP 500.

## kanban-epic-artifact-list-parameters
| Name | Type | Required | Default / Fallback | Notes |
|------|------|----------|--------------------|-------|
| `workspace_id` | string | optional | Uses `X-Ukar-Workspace` header, then `bootWorkspaceID`. | Identifies the workspace that owns the epic. |
| `epic_id` | string | **required** | None | Identifies the epic whose artifacts the endpoint lists. Returns HTTP 400 if empty. |

## kanban-epic-artifact-list-example
```bash
curl -X POST http://localhost:8080/tools/kanban.epic-artifact-list \
  -H "Content-Type: application/json" \
  -d '{
        "workspace_id": "ws-123",
        "epic_id": "epic-456"
      }'
```

Expected response (success):

```json
[
  "src/module1/fileA.ts",
  "src/module2/fileB.ts",
  "docs/specs/epic-456.md"
]
```

Example without `workspace_id` (uses header or boot ID):

```bash
curl -X POST http://localhost:8080/tools/kanban.epic-artifact-list \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ws-789" \
  -d '{
        "epic_id": "epic-999"
      }'
```

## kanban-epic-artifact-list-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `epic_id` absent or empty string | 400 Bad Request | `"epic_id is required"` |
| `LedgerService.ListByEpic` returns an error | 500 Internal Server Error | String from `err.Error()` |
| Invalid (malformed) JSON payload | 400 Bad Request | Message from `httputil.DecodeJSON` |

## kanban-epic-artifact-list-antipatterns
- Do not leave out `epic_id`. The handler rejects the request before calling the service. Always include `epic_id`.
- Do not use GET, PUT, or DELETE. The endpoint accepts `POST` only. Other methods return HTTP 404.
- Do not expect a JSON object response. The API returns a JSON **array** of strings.
- Do not confuse `workspace_id` with `card_id`. The handler recognizes only `workspace_id` and `epic_id` and ignores `card_id`.
- Do not send an empty `workspace_id` without `X-Ukar-Workspace`. The handler falls back to `bootWorkspaceID`, which can query the wrong workspace.

<!-- Provenance: internal/infra/httpapi/kanban/artifact_ledger.go -->
