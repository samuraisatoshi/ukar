title: "icg.plan - Run a codegen plan (dry-run apply) for an environment"
namespace: oracle
domain: tools
tags: [icg, plan, codegen, dry-run, environment, force_destroy, timeout]
related_tools: []
search_phrases:
  - "How do I run a code generation plan for an environment?"
  - "What API endpoint runs icg.plan with a timeout?"
  - "How do I force resource destruction in an icg.plan request?"
  - "What errors does icg.plan return?"

## icg-plan
The `icg.plan` tool runs a code generation plan (dry-run apply) for one environment.
It accepts HTTP `POST` requests at `/tools/icg.plan` with a JSON body.
The handler checks that `env` is non-empty.
Then it sends the payload and the `X-Ukar-Session-ID` header to `ICGPlanSvc.PlanCodegen`.
On success, it returns the `PlanResult` JSON object.
On failure, it maps domain errors to HTTP status codes and JSON error payloads.

## icg-plan-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `env` | string | Yes | Target environment for the plan. If empty, the handler returns 400 Bad Request with `"env is required"`. |
| `force_destroy` | boolean | No | If `true`, allows destruction of protected resources. Default value is `false`. |
| `timeout_sec` | integer | No | Execution timeout in seconds. Default value is `0` (no explicit timeout). |
| `X-Ukar-Session-ID` (header) | string | No | Session ID sent to the service. If absent, the handler passes an empty string and does not validate it. |

## icg-plan-example
### cURL request (success)
```bash
curl -X POST http://localhost:8080/tools/icg.plan \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Session-ID: abc123" \
  -d '{
        "env": "staging",
        "force_destroy": true,
        "timeout_sec": 120
      }'
```

### Successful response (HTTP 200)
```json
{
  /* fields of icgapp.PlanResult; the service defines the exact schema */
}
```

### cURL request (missing `env`)
```bash
curl -X POST http://localhost:8080/tools/icg.plan \
  -H "Content-Type: application/json" \
  -d '{}'
```

### Response (HTTP 400)
```json
{
  "error": "env is required"
}
```

## icg-plan-errors
| Condition | HTTP Status | Response body |
|-----------|-------------|---------------|
| `env` missing or empty | 400 Bad Request | `{ "error": "env is required" }` |
| Service returns `icgapp.ErrNoPriorCompile` | 400 Bad Request | `{ "error": "<service error message>" }` |
| Service returns `icgapp.ErrDestroyProtected` | 422 Unprocessable Entity | `{ "error": "<service error message>" }` |
| Service returns `*icgapp.ErrPlanFailed` | 422 Unprocessable Entity | `{ "error": "<err.Error()>", "plan_output": "<err.Output>" }` |
| Service returns `*icgapp.ErrPlanTimeout` | 408 Request Timeout | `{ "error": "<err.Error()>", "plan_output": "<err.PartialOutput>" }` |
| Any other error | 500 Internal Server Error | `{ "error": "<err.Error()>" }` |

## icg-plan-antipatterns
- Do not omit `env`. The handler returns 400 if `env` is missing or empty.
- Do not send non-JSON payloads. `httputil.DecodeJSON` fails and stops the request without a clear message.
- Do not send `force_destroy` or `timeout_sec` as strings. Use a boolean for `force_destroy` and an integer for `timeout_sec`.
- Do not expect plain text errors for `ErrPlanFailed` or `ErrPlanTimeout`. Read both the `error` and `plan_output` JSON fields.
- Do not assume a fixed success schema. The handler returns `icgapp.PlanResult` as opaque JSON.
- Do not omit `X-Ukar-Session-ID` if the downstream service requires a session. Missing headers can cause authentication failures upstream.

<!-- Source: internal/infra/httpapi/icg/handler_plan.go, src/tools/icg.ts -->
