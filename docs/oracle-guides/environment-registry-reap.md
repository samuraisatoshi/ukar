title: "environment.registry-reap - Delete stale environment registry rows"
namespace: oracle
domain: tools
tags: [environment, registry, reap, garbage-collection, tool]
related_tools: [environment.registry-list, environment.registry-claim, environment.registry-release]
search_phrases:
  - "How to delete orphaned environment entries for a workspace"
  - "Delete stale environment registry rows older than X minutes"
  - "API to delete released environments from the registry"
  - "Tool to reap environment rows by state and age"

## environment-registry-reap
The **environment.registry-reap** tool calls `POST /tools/environment.registry-reap`.
It deletes stale rows from the durable environment registry that match the given states and optional age limit.

* It resolves the workspace from `X-Ukar-Workspace`, then body `workspace_id`, then the server boot default workspace.
* If you omit `states`, the tool reaps **orphan** and **released** environments by default.
* `older_than_minutes` limits deletion to rows untouched for at least that many minutes. If absent, the value defaults to 0 minutes.
* The endpoint returns HTTP 200 with a JSON array of deleted environment IDs. It applies defaults for a missing workspace or unknown states without errors.

## environment-registry-reap-parameters
| Parameter | Type | Required | Default | Behavior when absent |
|---|---|---|---|---|
| `workspace_id` | string | no | Boot workspace or header value | Reaps rows in the resolved workspace. |
| `states` | array of strings | no | `["orphan","released"]` | Reaps only rows matching the default states. |
| `older_than_minutes` | integer (minutes) | no | `0` | Makes rows of any age eligible for deletion. |

## environment-registry-reap-example
### Default reap (orphan and released, any age)
```bash
curl -X POST http://example.com/tools/environment.registry-reap \
     -H "Content-Type: application/json" \
     -d '{}'
```
**Response**
```json
{
  "reaped": ["env-abc123", "env-def456"]
}
```

### Custom reap (specific states, age filter)
```bash
curl -X POST http://example.com/tools/environment.registry-reap \
     -H "Content-Type: application/json" \
     -d '{
           "workspace_id": "ws-7890",
           "states": ["idle", "orphan"],
           "older_than_minutes": 60
         }'
```
**Response**
```json
{
  "reaped": ["env-ghi789"]
}
```

## environment-registry-reap-errors
* **400 Bad Request:** `httputil.DecodeJSON` returns 400 when the request body contains invalid JSON or wrong field types.
* The handler emits no other error codes. It proceeds with defaults even when repository lookup fails or you supply unknown states.

## environment-registry-reap-antipatterns
* **Omit `workspace_id` by mistake:** The tool falls back to the default workspace and can delete rows from the wrong workspace.
* **Send unknown state strings:** The handler converts strings to `envregistry.State` without checks. Unknown states match no rows and do nothing.
* **Expect this tool to remove live worktrees:** `registry-reap` deletes only the durable registry row. Remove the active worktree first with `worktree.manage`. Otherwise, the next reconciliation can recreate the row.
