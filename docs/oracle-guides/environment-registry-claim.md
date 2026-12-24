title: "environment.registry-claim - Reassign ownership of a registered environment"
namespace: oracle
domain: tools
tags: [environment, registry, claim, ownership, agent, restart]
related_tools: [environment.registry-list, environment.registry-reap, environment.registry-release]
search_phrases:
  - "How to claim an environment in the Ukar registry"
  - "Assign a new owner to an existing environment with environment.registry-claim"
  - "API to change ownership of a registered environment"
  - "Claim an orphaned environment after a restart"

## environment-registry-claim
The **environment.registry-claim** tool reassigns ownership of a durable environment row in the Ukar environment registry.
The request takes a JSON payload with `env_id`, the new `owner` identifier, and an optional `owner_kind`.
If `env_id` is absent or empty, the handler returns **400 Bad Request**.
If the registry does not contain `env_id`, the handler returns **404 Not Found**.
On success, the handler returns **200 OK** with the claimed environment ID and the new owner.

## environment-registry-claim-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `env_id` | string | yes | Identifier of the environment to claim. Cannot be empty. |
| `owner` | string | yes | New owner identifier, such as a session ID or alias. |
| `owner_kind` | string | no | Optional kind of owner, such as `dispatch`, `swarm`, or `manual`. |

## environment-registry-claim-example
**Request**

```bash
curl -X POST http://<host>/tools/environment.registry-claim \
  -H "Content-Type: application/json" \
  -d '{"env_id":"env-12345","owner":"session-abc","owner_kind":"dispatch"}'
```

**Success response (200 OK)**

```json
{
  "claimed": "env-12345",
  "owner": "session-abc"
}
```

**Error: missing `env_id` (400 Bad Request)**

```bash
curl -X POST http://<host>/tools/environment.registry-claim \
  -H "Content-Type: application/json" \
  -d '{"owner":"session-abc"}'
```

Response body:

```json
{
  "error": "env_id is required"
}
```

**Error: unknown `env_id` (404 Not Found)**

```bash
curl -X POST http://<host>/tools/environment.registry-claim \
  -H "Content-Type: application/json" \
  -d '{"env_id":"nonexistent","owner":"session-abc"}'
```

Response body:

```json
{
  "error": "environment not found: nonexistent"
}
```

## environment-registry-claim-errors
| Condition | HTTP Status | Message |
|---|---|---|
| `env_id` absent or empty after whitespace trim | 400 Bad Request | `"env_id is required"` |
| Registry does not contain `env_id` (claim returns false) | 404 Not Found | `"environment not found: <env_id>"` |

## environment-registry-claim-antipatterns
- **Omit `env_id` or send an empty string:** The handler returns 400. Always supply a valid identifier.
- **Claim an environment that does not exist:** The handler returns 404. List or create the environment first.
- **Assume the request requires `owner_kind`:** The field is optional. Invalid values can still cause errors in downstream checks.
- **Assume a specific workspace header:** The handler reads `X-Ukar-Workspace` or the request body. If neither exists, it uses the boot default workspace.
