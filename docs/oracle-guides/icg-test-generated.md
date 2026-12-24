title: "icg.test-generated - Run tests against generated artifacts for an environment"
namespace: oracle
domain: tools
tags: [icg, test, generated, environment]
related_tools: []
search_phrases:
  - "Run generated tests for an environment with icg.test-generated"
  - "How do I run the icg.test-generated tool?"
  - "icg.test-generated env parameter"
  - "Error env is required in icg.test-generated"

## icg-test-generated
The `icg.test-generated` tool runs tests against generated artifacts for one environment.
It requires a JSON payload with the target `env` field.
The handler validates the payload and calls the `TestGenerated` service method.
On success, it returns the service result as JSON.
On failure, it maps service errors to HTTP status codes.

## icg-test-generated-parameters
| Name | Type | Required | Behavior when missing or invalid |
|------|------|----------|----------------------------------|
| `env` | string | Yes | Returns 400 Bad Request with `"env is required"`. |

## icg-test-generated-example
### Request

```bash
curl -X POST http://localhost:8080/tools/icg.test-generated \
  -H "Content-Type: application/json" \
  -d '{"env":"staging"}'
```

### Successful response (HTTP 200)

```json
{
  /* fields of icgapp.GeneratedTestResult from the service */
}
```

### Error response (HTTP 400, missing `env`)

```json
{
  "error": "env is required"
}
```

## icg-test-generated-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `env` missing or empty | 400 Bad Request | `"env is required"` |
| Service returns `icgapp.ErrNoPriorCompile` | 400 Bad Request | `err.Error()` (exact error message) |
| Service returns `icgapp.ErrStaleArtifacts` | 400 Bad Request | `err.Error()` |
| Any other service error | 500 Internal Server Error | `err.Error()` |

## icg-test-generated-antipatterns
- Do not omit `env` or send an empty string. Always provide a non-empty `env` value.
- Do not assume every request returns HTTP 200. Handle 400 responses for `ErrNoPriorCompile` and `ErrStaleArtifacts`.
- Do not send extra fields. The handler reads only `env` and ignores extra keys. Keep the payload minimal.

<!-- Source files: internal/infra/httpapi/icg/handler_generatedtest.go, ukar-mcp/src/tools/icg.ts -->
