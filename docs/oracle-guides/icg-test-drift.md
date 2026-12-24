title: "icg.test-drift - Detect configuration drift between ICG and live cloud infrastructure"
namespace: oracle
domain: tools
tags: [icg, drift, configuration, cloud, infra]
related_tools: []
search_phrases:
  - "How do I detect drift between ICG and cloud infrastructure?"
  - "Tool to compare ICG configuration with live infrastructure"
  - "Check configuration drift with icg.test-drift"
  - "What does icg.test-drift do?"

## icg-test-drift
The `icg.test-drift` tool compares the declared ICG configuration against live cloud infrastructure for one environment.
It calls the internal ICG drift service and returns a `DriftResult` JSON object on success.
It accepts HTTP `POST` requests at `/tools/icg.test-drift`.
The JSON payload requires `env` and accepts an optional `types` filter list.

## icg-test-drift-parameters
| Parameter | Type | Required | Behavior when omitted |
|-----------|------|----------|-----------------------|
| `env` | string | Yes | The handler returns 400 Bad Request with `"env is required"`. |
| `types` | array of strings | No | Runs the drift check for all supported types (`omitempty`). |

## icg-test-drift-example
### cURL request (success)
```bash
curl -X POST http://localhost:8080/tools/icg.test-drift \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod-us-east1",
        "types": ["network", "iam"]
      }'
```

### Possible response (HTTP 200)
```json
{
  "summary": "Drift detected in 2 resources",
  "details": [
    {
      "resource": "network/vpc-1",
      "status": "drifted",
      "diff": { /* diff object */ }
    },
    {
      "resource": "iam/role-admin",
      "status": "drifted",
      "diff": { /* diff object */ }
    }
  ]
}
```
The Go application defines the exact shape of `DriftResult` and can include additional fields.

### cURL request (missing `env`)
```bash
curl -X POST http://localhost:8080/tools/icg.test-drift \
  -H "Content-Type: application/json" \
  -d '{}'
```

### Response (HTTP 400)
```json
{
  "error": "env is required"
}
```

## icg-test-drift-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `env` empty or missing | 400 Bad Request | `"env is required"` |
| Service returns `icgapp.ErrNoGCPCredentials` | 422 Unprocessable Entity | Service error string (for example, `"no GCP credentials found"`) |
| Any other error from `TestDrift` | 500 Internal Server Error | Service error string |

## icg-test-drift-antipatterns
- Do not omit `env`. The handler returns 400 if `env` is empty or missing.
- Do not use a non-POST method. The route accepts only POST and returns 404 for other methods.
- Do not send malformed JSON. `httputil.DecodeJSON` fails and returns without a response body. Set `Content-Type: application/json`.
- Do not send `types` as a non-array. Use an array of strings or omit the field.
- Do not assume a fixed response schema. The source does not document all `DriftResult` fields, so parse it as opaque JSON.
