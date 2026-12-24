title: "kanban.card-artifact-record - record artifact files for a kanban card"
namespace: oracle
domain: tools
tags: [kanban, artifact, ledger, record, card]
related_tools: [kanban.card-artifact-list, kanban.epic-artifact-list]
search_phrases:
  - "How to record files produced by a kanban card"
  - "API to record artifact paths for a card in Ukar"
  - "Save file paths for a card in the artifact ledger"
  - "POST endpoint to log card artifacts"

## kanban-card-artifact-record
The `kanban.card-artifact-record` HTTP endpoint records file paths produced or changed by one kanban card.
The endpoint accepts a JSON payload with a required `card_id`, an optional `workspace_id`, and an optional `file_paths`.
If `workspace_id` is absent, the handler reads the `X-Ukar-Workspace` header.
If the header is also absent, the handler uses the boot workspace ID.
On success, the endpoint returns HTTP 200 with JSON `true`.

## kanban-card-artifact-record-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `workspace_id` | string | optional | Workspace ID. If absent, the handler uses `X-Ukar-Workspace` or the boot workspace ID. |
| `card_id` | string | **required** | Kanban card ID whose artifacts the endpoint records. |
| `file_paths` | []string | optional | List of file paths for the card. An empty list is valid and performs no change. |

## kanban-card-artifact-record-example
```bash
curl -X POST http://localhost:8080/tools/kanban.card-artifact-record \
  -H "Content-Type: application/json" \
  -d '{
        "workspace_id": "ws-123",
        "card_id": "card-456",
        "file_paths": [
          "src/module/foo.go",
          "docs/specification.md"
        ]
      }'
```

**Expected response (success):**
```json
true
```

### Example without explicit workspace (uses header)
```bash
curl -X POST http://localhost:8080/tools/kanban.card-artifact-record \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ws-789" \
  -d '{
        "card_id": "card-999",
        "file_paths": ["build/output.bin"]
      }'
```

**Response:** `true`

## kanban-card-artifact-record-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `card_id` absent in payload | 400 Bad Request | `"card_id is required"` |
| Invalid JSON body | 400 Bad Request (via `httputil.DecodeJSON`) | Utility error message |
| `LedgerService.Record` returns an error | 500 Internal Server Error | String from `err.Error()` |

## kanban-card-artifact-record-antipatterns
- Do not leave out `card_id`. The handler rejects the request with HTTP 400. Always send a non-empty `card_id`.
- Do not send an empty JSON object. Even when you use the workspace fallback, the request still requires `card_id`.
- Do not rely on the default workspace across multiple workspaces. Set `workspace_id` explicitly to avoid writes to the boot workspace.
- Do not send malformed JSON. `httputil.DecodeJSON` stops the request on decode errors.
- Do not put non-string items in `file_paths`. The array accepts strings only. Other types cause JSON decode errors.

<!-- Provenance: internal/infra/httpapi/kanban/artifact_ledger.go -->
