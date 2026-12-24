title: "kanban.agent-profile-epic-set - create or update an epic agent profile"
namespace: oracle
domain: tools
tags: [kanban, agent-profile, epic, upsert]
related_tools: [kanban.agent-profile-card-set, kanban.agent-profile-resolve]
search_phrases:
  - "How to set skills, learnings, dos, and donts for a kanban epic"
  - "API to create or update an epic profile for an agent"
  - "POST request to /tools/kanban.agent-profile-epic-set"
  - "Update epic context in a workspace with a JSON payload"

## kanban-agent-profile-epic-set
`kanban.agent-profile-epic-set` creates or updates (upserts) an agent profile for one epic.
The endpoint accepts a JSON payload with `epic_id` and four optional string lists: `skills`, `learnings`, `dos`, and `donts`.
If the request has no `workspace_id`, the handler reads the `X-Ukar-Workspace` header.
If the header is also absent, the handler uses the server boot workspace ID (`bootWorkspaceID`).
The handler calls `ProfileService.UpsertEpicProfile` for the selected workspace.
On success, the endpoint returns HTTP 200 with JSON `true`.

## kanban-agent-profile-epic-set-parameters
| Parameter | Type | Required | Default / Fallback | Behavior if absent |
|-----------|------|----------|--------------------|--------------------|
| `workspace_id` | string | Optional | Uses `X-Ukar-Workspace` header, then `bootWorkspaceID`. | No error. The handler uses the fallback workspace. |
| `epic_id` | string | **Required** | None | Returns 400 Bad Request with `"epic_id is required"`. |
| `skills` | []string | Optional | Empty list | No error. The handler sends an empty list to the service. |
| `learnings` | []string | Optional | Empty list | No error. |
| `dos` | []string | Optional | Empty list | No error. |
| `donts` | []string | Optional | Empty list | No error. |

## kanban-agent-profile-epic-set-example
**Successful request**

```bash
curl -X POST http://localhost:8080/tools/kanban.agent-profile-epic-set \
  -H "Content-Type: application/json" \
  -d '{
        "workspace_id": "ws-123",
        "epic_id": "epic-42",
        "skills": ["golang", "microservices"],
        "learnings": ["distributed tracing"],
        "dos": ["log requests"],
        "donts": ["ignore errors"]
      }'
```

**Response (HTTP 200 OK)**

```json
true
```

**Error when `epic_id` is absent**

```bash
curl -X POST http://localhost:8080/tools/kanban.agent-profile-epic-set \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"ws-123","skills":["golang"]}'
```

**Response (HTTP 400 Bad Request)**

```json
{
  "error": "epic_id is required"
}
```

## kanban-agent-profile-epic-set-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `epic_id` absent in payload | 400 Bad Request | `"epic_id is required"` |
| `ProfileService.UpsertEpicProfile` returns an error | 500 Internal Server Error | Error string from the service (for example, database failure). |

## kanban-agent-profile-epic-set-antipatterns
- Do not send `card_id` instead of `epic_id`. The handler checks only `epic_id`, ignores `card_id`, and returns HTTP 400.
- Do not leave out `epic_id`. Always send a non-empty `epic_id` value.
- Do not use this endpoint to read a profile. Use `/tools/kanban.agent-profile-resolve` for reads.
- Do not send an empty JSON object. The handler does not select a default epic and returns HTTP 400.

<!-- Provenance: internal/infra/httpapi/kanban/agent_profile.go -->
