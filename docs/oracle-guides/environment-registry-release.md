title: "environment.registry-release - Drop a single environment registry row"
namespace: oracle
domain: tools
tags: [environment, registry, release, idempotent]
related_tools: [environment.registry-list, environment.registry-reap, environment.registry-claim]
search_phrases:
  - "How to delete an environment from the registry"
  - "Delete a single env_id with environment.registry-release"
  - "Idempotent release of an environment row via Ukar tool"

## environment-registry-release
`environment.registry-release` deletes one durable row from the environment registry.
The operation is idempotent.
If `env_id` does not exist, the call still returns 200 OK.
The tool does not remove a live worktree.
Remove live worktrees first with `worktree.manage`.
The handler resolves the workspace from `X-Ukar-Workspace`, then body `workspace_id`, then the boot default workspace.

## environment-registry-release-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `env_id` | string | yes | Identifier of the environment to release. Do not pass an empty value after whitespace trim. |

If `env_id` is absent or empty, the handler returns HTTP 400 with `"env_id is required"`.

## environment-registry-release-example
### Successful release
```bash
curl -X POST https://api.example.com/tools/environment.registry-release \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ws-123" \
  -d '{"env_id":"my-env-42"}'
```
**Response (200 OK)**
```json
{
  "released": "my-env-42"
}
```

### Missing `env_id` (error)
```bash
curl -X POST https://api.example.com/tools/environment.registry-release \
  -H "Content-Type: application/json" \
  -d '{}'
```
**Response (400 Bad Request)**
```json
{
  "error": "env_id is required"
}
```

## environment-registry-release-errors
| Condition | HTTP Status | Message |
|---|---|---|
| `env_id` absent or empty after whitespace trim | 400 Bad Request | `"env_id is required"` |
| Invalid JSON payload | 400 Bad Request | Message from `httputil.DecodeJSON`. |
| Unexpected registry failure | 500 Internal Server Error | Error from the HTTP framework. |

## environment-registry-release-antipatterns
- **Expect the tool to remove a live worktree:** It deletes only the registry row. Remove live worktrees separately with `worktree.manage`.
- **Omit the workspace identifier:** Without `X-Ukar-Workspace` or body `workspace_id`, the handler uses the boot default workspace.
- **Send an empty `env_id`:** After `TrimSpace`, the handler rejects empty strings with 400. Pass a non-empty identifier.
- **Expect an error on a second call:** The tool is idempotent. Repeat calls with the same `env_id` return 200 OK.
