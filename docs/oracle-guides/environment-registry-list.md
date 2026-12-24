title: "environment.registry-list - List durable environment registry"
namespace: oracle
domain: tools
tags: [environment, registry, list, control-plane]
related_tools: ["environment.registry-reap","environment.registry-claim","environment.registry-release"]
search_phrases:
  - "How to list all environments after an Ukar restart"
  - "Show the durable environment registry for a workspace"
  - "Which environments are orphaned or active in the current session"
  - "List environments with owner filter and minimum age"

## environment-registry-list
`environment.registry-list` is an HTTP POST tool that returns the durable environment registry for a workspace.
It reads the workspace ID from the `X-Ukar-Workspace` header first.
If that header is absent, it checks `workspace_id` in the request body, then the server boot default workspace.

When enabled, the handler reconciles persisted registry rows against the live runtime by probing the repository root:
* It marks rows with no live environment as `orphan`.
* It reports live environments with no registry row under `untracked`.

The response contains three top-level fields:
* `environments`: Array of registry rows that match the optional request filters.
* `untracked`: Array of live environment IDs absent from the durable registry. Present only after successful reconciliation.
* `reconciled`: Boolean that shows whether the reconciliation step runs.

## environment-registry-list-parameters
| Parameter | Type | Required | Default or behavior when absent |
|---|---|---|---|
| `workspace_id` | string | no | Uses `X-Ukar-Workspace`. If absent, uses the boot default workspace. |
| `owner` | string | no | Applies no owner filter. |
| `state` | string | no | Applies no state filter. Valid values: `"active"`, `"idle"`, `"orphan"`, `"released"` (maps to `envregistry.State`). |
| `min_age_minutes` | integer | no | Applies no age filter. |
| `reconcile` | boolean | no | If absent or `true`, reconciles against the live runtime when a probe and repository root exist. If `false`, skips reconciliation and sets `reconciled` to `false`. |

## environment-registry-list-example
### Request (curl)
```bash
curl -X POST http://localhost:8080/tools/environment.registry-list \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ws-12345" \
  -d '{
        "owner": "agent-01",
        "state": "orphan",
        "min_age_minutes": 30,
        "reconcile": true
      }'
```

### Success response (HTTP 200)
```json
{
  "environments": [
    {
      "env_id": "env-abc",
      "owner": "agent-01",
      "owner_kind": "agent",
      "state": "orphan",
      "created_at": "2024-08-01T12:34:56Z",
      "last_used_at": "2024-08-02T08:00:00Z"
    }
  ],
  "untracked": [
    "env-live-xyz"
  ],
  "reconciled": true
}
```

## environment-registry-list-errors
| Condition | HTTP status | Message |
|---|---|---|
| `httputil.DecodeJSON` fails to decode invalid JSON or mismatched types | 400 | Message from `httputil.DecodeJSON`. |
| Runtime probe failure | 200 | The handler logs the failure, returns `reconciled: false`, and omits `untracked`. |

## environment-registry-list-antipatterns
* **Disable `reconcile` when you need live accuracy:** Setting `reconcile` to `false` or using a nil probe skips live checks. `untracked` stays empty and stale rows can keep the wrong state.
* **Send malformed JSON or wrong field types:** `httputil.DecodeJSON` rejects type mismatches with a generic 400 error.
* **Assume live details appear when reconciliation fails:** If the probe cannot access the repository root, the handler skips reconciliation. Always check the `reconciled` field.
* **Rely on `workspace_id` when `X-Ukar-Workspace` exists:** The header takes precedence. The handler ignores a different `workspace_id` in the body.
