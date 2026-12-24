title: "icg.policy-deactivate - Deactivate a policy by ID"
namespace: oracle
domain: tools
tags: [icg, policy, deactivate]
related_tools: []
search_phrases:
  - "How do I deactivate an ICG policy?"
  - "Deactivate a policy by ID with the ICG API"
  - "icg.policy-deactivate endpoint usage"
  - "API call to disable a policy in ICG"

## icg-policy-deactivate
The `icg.policy-deactivate` endpoint disables one stored policy by its unique `id`.
It accepts HTTP `POST` requests at `/tools/icg.policy-deactivate`.
The handler calls the ICG service to set the policy status to inactive.
No other payload fields are necessary.

## icg-policy-deactivate-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `id` | string | Yes | Unique identifier of the policy to deactivate. |

If `id` is missing or not a string, request validation fails before the service call.

## icg-policy-deactivate-example
```bash
curl -X POST http://<host>/tools/icg.policy-deactivate \
  -H "Content-Type: application/json" \
  -d '{"id":"policy-abc123"}'
```

A successful response (HTTP 200) returns a minimal JSON object:

```json
{
  "status": "deactivated",
  "id": "policy-abc123"
}
```

The ICG service implementation defines the exact response format.

## icg-policy-deactivate-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| Missing `id` or non-string value | 400 Bad Request | Request schema validation error |
| Unknown or nonexistent policy `id` | 404 Not Found | Policy not found |
| Internal service failure | 500 Internal Server Error | Unexpected error during policy deactivation |

Only the 400 validation error comes directly from the TypeScript schema.
The other status codes follow standard REST API conventions.

## icg-policy-deactivate-antipatterns
- Do not use GET or other HTTP methods. The endpoint accepts only POST and returns 405 Method Not Allowed for other methods.
- Do not omit `id`. Validation fails with 400 before the handler calls the service.
- Do not send a non-string `id` such as a number or object. The schema requires a string.
- Do not deactivate an inactive policy unnecessarily. Check the policy status first when possible.

---
// Go source: internal/infra/httpapi/icg/handler.go
// TypeScript source: ukar-mcp/src/tools/icg.ts
