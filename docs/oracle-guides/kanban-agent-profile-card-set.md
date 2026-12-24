title: "kanban.agent-profile-card-set - Upsert card-level agent profile"
namespace: oracle
domain: tools
tags: [kanban, agent-profile, card, upsert, http, api]
related_tools: [kanban.agent-profile-epic-set, kanban.agent-profile-resolve]
search_phrases:
  - "How do I add skills to a kanban card via API?"
  - "Endpoint to update a card profile in Ukar"
  - "POST kanban.agent-profile-card-set to set skills and learnings"
  - "HTTP 400 error when calling kanban.agent-profile-card-set without card_id"

## kanban-agent-profile-card-set
This endpoint accepts **POST** requests at `/tools/kanban.agent-profile-card-set`. It saves agent profile fields for a specific **card** in a workspace. It calls `ProfileService.UpsertCardProfile`.

Missing `card_id` fails the request. Otherwise the service stores `skills`, `learnings`, `dos`, and `donts` (even if empty). The handler reads workspace from `workspace_id` in the body, then from `X-Ukar-Workspace`, and then from `bootWorkspaceID`. On success, it returns JSON boolean `true`.

## kanban-agent-profile-card-set-parameters
- **workspace_id** (string, optional) - target workspace. If omitted, the handler checks `X-Ukar-Workspace`, then `bootWorkspaceID`.
- **card_id** (string, **required**) - unique card identifier. Missing value returns HTTP 400 `"card_id is required"`.
- **skills** (array of strings, optional) - skills for the card.
- **learnings** (array of strings, optional) - learnings for the card.
- **dos** (array of strings, optional) - recommended practices for the card.
- **donts** (array of strings, optional) - practices to avoid for the card.

## kanban-agent-profile-card-set-example
**Request**

```http
POST /tools/kanban.agent-profile-card-set HTTP/1.1
Content-Type: application/json
X-Ukar-Workspace: workspace-123

{
  "card_id": "card-42",
  "skills": ["typescript", "go"],
  "learnings": ["error handling", "http middleware"],
  "dos": ["write tests", "use interfaces"],
  "donts": ["hard-code strings"]
}
```

**Success response (200 OK)**

```json
true
```

**Request without `card_id` (error example)**

```http
POST /tools/kanban.agent-profile-card-set HTTP/1.1
Content-Type: application/json

{
  "skills": ["javascript"]
}
```

**Error response (400 Bad Request)**

```json
{
  "error": "card_id is required"
}
```

## kanban-agent-profile-card-set-errors
- **400 Bad Request** - `"card_id is required"` when `card_id` is missing in the payload.
- **400 Bad Request** - JSON parse error from `httputil.DecodeJSON` when the body is invalid JSON.
- **500 Internal Server Error** - any error from `ProfileService.UpsertCardProfile`, such as storage or validation failure. The body contains the original error message.

## kanban-agent-profile-card-set-antipatterns
- **Omit `card_id`.** The API requires `card_id`. Requests without it fail with HTTP 400.
- **Omit both `workspace_id` and `X-Ukar-Workspace`.** The handler falls back to `bootWorkspaceID`. This can write to the wrong workspace.
- **Expect an object or array in the response.** The API returns only `true` on success. Parsing an object or list fails on the client.
- **Send unknown fields (such as `extra_field`).** `httputil.DecodeJSON` ignores unknown fields silently. Relying on them causes unexpected behavior.

<!-- Provenance: internal/infra/httpapi/kanban/agent_profile.go -->
