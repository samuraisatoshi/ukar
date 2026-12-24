title: "kanban.agent-profile-resolve - read a card agent profile"
namespace: oracle
domain: tools
tags: [kanban, agent, profile, resolve, http, api]
related_tools: [kanban.agent-profile-epic-set, kanban.agent-profile-card-set]
search_phrases:
  - "How to get an agent profile for a kanban card in the Ukar API"
  - "Resolve card profile in a kanban workspace"
  - "Get skills and learnings for a card with kanban.agent-profile-resolve"
  - "API call to read a card agent profile in Ukar"

## kanban-agent-profile-resolve
`kanban.agent-profile-resolve` reads the merged agent profile for one Kanban card.
The request takes a JSON payload with a required `card_id` and an optional `workspace_id`.
If `workspace_id` is absent, the handler reads `X-Ukar-Workspace`.
If the header is also absent, the handler uses the server boot workspace ID.
The handler calls `ProfileService.Resolve` with `card_id` for the selected workspace.
On success, the endpoint returns HTTP 200 with merged `skills`, `learnings`, `dos`, and `donts` (epic first, then card).

## kanban-agent-profile-resolve-parameters
| Parameter | Type | Required | Source | Behavior if absent |
|-----------|------|----------|--------|--------------------|
| `workspace_id` | string | Optional | JSON field `workspace_id` | The handler calls `effectiveWS(r)`. It checks `X-Ukar-Workspace`, then uses the boot workspace ID. |
| `card_id` | string | **Required** | JSON field `card_id` | Returns **400 Bad Request** with `"card_id is required"`. |

## kanban-agent-profile-resolve-example
**Successful resolve**

```bash
curl -X POST http://localhost:8080/tools/kanban.agent-profile-resolve \
  -H "Content-Type: application/json" \
  -d '{
        "workspace_id": "ws-123",
        "card_id": "card-456"
      }'
```

*Response (200 OK)*

```json
{
  "skills": ["golang", "design"],
  "learnings": ["async patterns"],
  "dos": ["write tests"],
  "donts": ["hard-code values"]
}
```

**Use the `X-Ukar-Workspace` header instead of `workspace_id`**

```bash
curl -X POST http://localhost:8080/tools/kanban.agent-profile-resolve \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ws-789" \
  -d '{
        "card_id": "card-999"
      }'
```

*Response:* 200 OK with the JSON profile for the workspace in the header.

**Error - absent `card_id`**

```bash
curl -X POST http://localhost:8080/tools/kanban.agent-profile-resolve \
  -H "Content-Type: application/json" \
  -d '{}'
```

*Response (400 Bad Request)*

```json
{
  "error": "card_id is required"
}
```

## kanban-agent-profile-resolve-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `card_id` absent or empty | 400 Bad Request | `"card_id is required"` |
| `svc.Resolve` returns `kanban.ErrNotFound` | 404 Not Found | `err.Error()` string |
| Any other error from `svc.Resolve` | 500 Internal Server Error | `err.Error()` string |
| Malformed JSON body | 400 Bad Request (via `httputil.DecodeJSON`) | Utility error message |

## kanban-agent-profile-resolve-antipatterns
- Do not send a GET request. The endpoint accepts POST only. GET returns 404 from the router.
- Do not leave out the request body. `DecodeJSON` fails and returns HTTP 400 with a generic error.
- Do not send an empty string for `card_id`. The handler returns 400 `"card_id is required"`.
- Do not rely on workspace fallback without `X-Ukar-Workspace`. If no boot workspace ID exists, the handler queries an empty workspace and returns 404 or 500.

<!-- Provenance: internal/infra/httpapi/kanban/agent_profile.go -->
