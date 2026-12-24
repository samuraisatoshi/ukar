title: "icg.assess-status - Get the current assessment schedule and last-run status"
namespace: oracle
domain: tools
tags: [icg, assessment, schedule, status, env]
related_tools: []
search_phrases:
  - "how to retrieve the current assessment schedule"
  - "what was the last run status of an ICG assessment"
  - "get assessment status for a specific environment"
  - "show scheduled assessment details for an env"

## icg-assess-status
The `icg.assess-status` tool queries the ICG service for the assessment schedule of an environment.
It returns the status of the most recent assessment run.
The HTTP endpoint is `POST /tools/icg.assess-status`.

## icg-assess-status-parameters
| Name | Type | Required | Description |
|------|------|----------|-------------|
| `env` | string | Yes | Identifier of the target environment for the assessment schedule and last-run status. |

## icg-assess-status-example
```bash
curl -X POST http://<host>/tools/icg.assess-status \
  -H "Content-Type: application/json" \
  -d '{"env":"prod"}'
```

**Payload:**
```json
{
  "env": "prod"
}
```

**Expected response:** The service returns a JSON object with schedule details and the last-run status for `prod`.
The exact shape depends on the backend implementation.

## icg-assess-status-errors
The source code defines no explicit error responses for this endpoint.
The Zod validation layer reports invalid input, such as a missing or non-string `env`.
It typically returns `400 Bad Request` with a validation message.

## icg-assess-status-antipatterns
- **Do not omit `env`.** Validation fails because `env` is mandatory and must be a string.
- **Do not pass a non-string value for `env`.** Zod rejects the payload with a validation error.
- **Do not use an unsupported HTTP method.** The endpoint accepts only `POST`. Other methods return `404 Not Found` or a method-not-allowed error.
