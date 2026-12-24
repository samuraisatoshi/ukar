title: "icg.gate-check - Check if all ICG gates pass for an environment"
namespace: oracle
domain: tools
tags: [icg, gate, check, environment, policy, api]
related_tools: [icg.type-register, icg.type-list, icg.relation-register, icg.relation-list, icg.entity-register, icg.entity-get, icg.entity-update, icg.entity-list, icg.entity-delete, icg.entity-refresh-status, icg.edge-link, icg.graph-view, icg.derive-consumers, icg.policy-add, icg.policy-list, icg.policy-deactivate, icg.compliance-eval, icg.compliance-report, icg.diff, icg.assess-schedule, icg.assess-status, icg.gate-list, icg.import-from-state, icg.discover, icg.entity-history, icg.edge-history, icg.lifecycle-next, icg.resolve-config, icg.env-workspace-link, icg.snapshot-export, icg.snapshot-restore]
search_phrases:
  - "How can I check if all ICG gates pass for an environment?"
  - "Check ICG gate status via API"
  - "Run a gate check for an environment in ICG"
  - "ICG gate check endpoint usage"

## icg-gate-check
The `icg.gate-check` tool checks whether all ICG gates pass for an environment.
Call this tool with `POST /tools/icg.gate-check`.
The request payload must match the TypeScript tool schema.
The Go handler `handleGateCheck` runs the check, but the provided source omits its internal logic.

## icg-gate-check-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `env` | string | yes | Identifier of the environment for the gate check. |
| `override_reason` | string | no | Optional text reason to override gate results. |

## icg-gate-check-example
```bash
curl -X POST http://<host>/tools/icg.gate-check \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod-us-east-1",
        "override_reason": "Emergency deployment"
      }'
```
The service implementation defines the response body format.
The available source code does not specify the response fields.

## icg-gate-check-errors
The provided source does not define custom error codes or messages for this endpoint.
Errors follow standard server HTTP handling (`400` for malformed JSON, `500` for internal failures).

## icg-gate-check-antipatterns
- **Do not omit `env`.** Validation rejects requests without `env` because the schema requires it.
- **Do not pass non-string values for `env` or `override_reason`.** Request parsing fails with a type validation error.
- **Do not assume a fixed response shape.** Treat the payload as opaque until you check runtime output or documentation.

<!-- Source files: handler.go (Go), icg.ts (TypeScript) -->
