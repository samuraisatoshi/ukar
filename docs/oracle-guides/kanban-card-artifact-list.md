title: "kanban.card-artifact-list - list artifact files for a card"
namespace: oracle
domain: tools
tags: [kanban, artifact, list, card, workspace]
related_tools: [kanban.card-artifact-record, kanban.epic-artifact-list]
search_phrases:
  - "How to list files produced by a kanban card"
  - "Get the artifact list linked to a specific card"
  - "Endpoint to retrieve file paths for a card"
  - "HTTP call to get card artifacts in Ukar"

## kanban-card-artifact-list
This endpoint exposes **POST /tools/kanban.card-artifact-list**.
It accepts a JSON payload with a required `card_id` and an optional `workspace_id`.
If `workspace_id` is absent, the handler reads the `X-Ukar-Workspace` header.
If the header is also absent, the handler uses the boot workspace ID (`bootWorkspaceID`).
The handler queries the workspace `LedgerService` and returns the recorded file paths (`[]string`) for the card.

On success, the endpoint returns HTTP **200 OK** with a JSON string array.
For validation errors or internal failures, it returns a JSON error with the matching HTTP status code.

## kanban-card-artifact-list-parameters
- **workspace_id** (string, optional): Workspace that owns the card. If absent, the handler reads `X-Ukar-Workspace`, then uses `bootWorkspaceID`.
- **card_id** (string, required): Unique card ID whose artifacts the endpoint lists. If absent, the endpoint returns HTTP 400 with `"card_id is required"`.

## kanban-card-artifact-list-example
```bash
curl -X POST http://localhost:8080/tools/kanban.card-artifact-list \
  -H "Content-Type: application/json" \
  -d '{
        "workspace_id": "ws-123",
        "card_id": "card-456"
      }'
```

**Expected response (200 OK):**
```json
[
  "src/main.go",
  "docs/specification.md",
  "tests/card_test.go"
]
```

*Example with the workspace header instead of the body field:*
```bash
curl -X POST http://localhost:8080/tools/kanban.card-artifact-list \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ws-123" \
  -d '{
        "card_id": "card-456"
      }'
```

## kanban-card-artifact-list-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `card_id` absent in payload | 400 Bad Request | `"card_id is required"` |
| `LedgerService` fails to read the list | 500 Internal Server Error | String from `err.Error()` |

## kanban-card-artifact-list-antipatterns
- Do not leave out `card_id`. The endpoint rejects the request with HTTP 400.
- Do not use GET. The handler accepts POST only. GET returns HTTP 404.
- Do not send an empty `workspace_id` without `X-Ukar-Workspace`. The handler uses `bootWorkspaceID`, which can point to the wrong workspace.
- Do not send `file_paths` or other unknown fields. The decoder ignores them and they do not change behavior.

<!-- Provenance: internal/infra/httpapi/kanban/artifact_ledger.go -->
