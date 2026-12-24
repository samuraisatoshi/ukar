title: "kanban.agent-context-resolve - Resolve agent-context for an epic or card"
namespace: oracle
domain: tools
tags: [kanban, agent-context, resolve, epic, card, profile, ledger, authorization]
related_tools: [kanban.agent-profile-resolve, kanban.card-artifact-list, kanban.epic-artifact-list]
search_phrases:
  - "How do I get the profile for an epic or card via kanban.agent-context-resolve?"
  - "Resolve agent context for a specific card"
  - "What is the response format of kanban.agent-context-resolve?"
  - "How does authorization work on /tools/kanban.agent-context-resolve?"

## kanban-agent-context-resolve
This tool exposes **POST /tools/kanban.agent-context-resolve**. It returns the agent-context of an epic or card in a Kanban workspace. It backs the `ukar://{workspace_id}/agent-context/{epic,card}/{id}` ResourceTemplate in `ukar-mcp` (TS).

Behavior depends on `kind` (`"epic"` or `"card"`):
- For `kind="epic"`, it fetches the epic profile via `ProfileService.GetEpicProfile`.
- For `kind="card"`, it resolves the merged epic+card profile via `ProfileService.Resolve` and lists artifacts via `LedgerService.ListByCard`.

The response is always a JSON object with 3 keys: `kind`, `profile`, and `artifacts`. For `epic`, `artifacts` is always `[]` because the ledger indexes only cards today. It never flattens both objects together, avoiding key collisions between profile and ledger.

## kanban-agent-context-resolve-parameters
| Name | Type | Required? | Notes |
|------|------|-----------|-------|
| Header `X-Ukar-Workspace` | string | Optional | Caller (actor) workspace. If omitted, the handler uses `bootWorkspaceID`. |
| `workspace_id` (body) | string | Optional | Target workspace. If empty, it defaults to the actor workspace (same-workspace, no group check). |
| `kind` (body) | string | Required | Must be `"epic"` or `"card"`. |
| `epic_id` (body) | string | Conditional | Required when `kind="epic"`. |
| `card_id` (body) | string | Conditional | Required when `kind="card"`. |

Missing `epic_id` for `kind="epic"` returns HTTP 400 `"epic_id is required for kind=epic"`. Missing `card_id` for `kind="card"` returns HTTP 400 `"card_id is required for kind=card"`. Any other `kind` returns HTTP 400 `kind must be "epic" or "card", got "<value>"`.

## kanban-agent-context-resolve-example
### Example 1 - Resolve an epic profile
```bash
curl -X POST http://localhost:8080/tools/kanban.agent-context-resolve \
     -H "Content-Type: application/json" \
     -d '{
           "kind": "epic",
           "epic_id": "epic-789"
         }'
```
**Expected response (200 OK)**
```json
{
  "kind": "epic",
  "profile": { "EpicID": "epic-789", "Skills": [], "Learnings": [], "Dos": [], "Donts": [] },
  "artifacts": []
}
```

### Example 2 - Resolve card profile and artifacts (authorized cross-workspace)
```bash
curl -X POST http://localhost:8080/tools/kanban.agent-context-resolve \
     -H "Content-Type: application/json" \
     -H "X-Ukar-Workspace: WS-ORCH" \
     -d '{
           "workspace_id": "WS-COMPONENT",
           "kind": "card",
           "card_id": "card-321"
         }'
```
**Expected response (200 OK)**
```json
{
  "kind": "card",
  "profile": { "CardID": "card-321", "EpicID": "epic-789", "Skills": ["go"], "Learnings": [], "Dos": [], "Donts": [] },
  "artifacts": ["internal/app/x.go"]
}
```

## kanban-agent-context-resolve-errors
| HTTP Code | Condition | Message |
|-----------|-----------|---------|
| 400 | `kind` missing or invalid | `kind must be "epic" or "card", got "<value>"` |
| 400 | `kind="epic"` and empty `epic_id` | `epic_id is required for kind=epic` |
| 400 | `kind="card"` and empty `card_id` | `card_id is required for kind=card` |
| 403 | Target differs from actor and header is absent | `cannot authorize agent-context resolve into "<target>": caller workspace is not resolvable` |
| 403 | Target differs from actor and workspaces are in different groups (`WorkspaceAuthorizer.IsAuthorized` returns `false`) | `workspace "<actor>" is not authorized to read agent-context in "<target>" (not in the same group)` |
| 500 | Profile lookup failure (epic or card) | Error message from `ProfileService` |
| 500 | Artifact list failure (`kind="card"` only) | Error message from `LedgerService` |
| 500 | `authorizer.IsAuthorized` returns an error | `authorization check failed: <error>` |

## kanban-agent-context-resolve-antipatterns
- **Omit `X-Ukar-Workspace` for cross-workspace calls.** Without the header, the actor falls back to `bootWorkspaceID`. A different body `workspace_id` triggers HTTP 403 when an authorizer is active.
- **Send `card_id` with `kind="epic"` (or `epic_id` with `kind="card"`).** The handler validates only the field for `kind`. It ignores the other field silently.
- **Expect artifacts when `kind="epic"`.** `artifacts` is always `[]` for epics because the ledger indexes only cards.
- **Confuse actor workspace with target workspace.** Body `workspace_id` is always the target. Actor always comes from the header or boot config. The body cannot self-authorize.
- **Assume this route mutates data.** It is strictly read-only over POST. It never creates or updates profiles or ledger rows.
- **Assume `WorkspaceAuthorizer == nil` blocks cross-workspace calls.** The opposite happens. Without `.WithAuthorizer(...)`, the handler skips the check (`if h.authorizer != nil && target != actor`). It accepts any `workspace_id` (fail-open by design, matching `cardtask.decompose` and `cardtask.create`). HTTP 403 occurs only when a configured authorizer denies access.

<!-- Provenance: internal/infra/httpapi/kanban/agent_context_resource.go -->
