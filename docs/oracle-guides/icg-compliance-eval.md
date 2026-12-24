title: "icg.compliance-eval — Evaluate compliance for a single entity against active policies."
namespace: oracle
domain: tools
tags: [compliance, evaluation, icg, entity, policy]
related_tools: [icg.policy-add, icg.policy-list, icg.policy-deactivate, icg.compliance-report, icg.diff]
search_phrases:
  - "How can I evaluate compliance for an entity using ICG?"
  - "Run compliance evaluation for a specific entity ID"
  - "Check active policy compliance with icg.compliance-eval"
  - "What payload does icg.compliance-eval expect?"

## icg-compliance-eval
The `icg.compliance-eval` endpoint accepts HTTP `POST /tools/icg.compliance-eval` and runs compliance evaluation.
It checks one entity (when supplied) against all active ICG policies and returns the outcome.

If an environment has no targets for a policy, the service counts that policy as skipped.
It also lists that policy in `NotEvaluated` with `env`, `policy_id`, and `reason`.
The result then includes a `Notice` stating that zero violations do not prove compliance for those policies.
Read `NotEvaluated` before you declare an environment compliant.

## icg-compliance-eval-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `env` | string | Yes | Environment identifier for the evaluation. |
| `entity_id` | string | No | Entity identifier to evaluate. If omitted, the service runs its default scope or checks all entities. |

## icg-compliance-eval-example
```bash
curl -X POST http://<host>/tools/icg.compliance-eval \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod",
        "entity_id": "entity-1234"
      }'
```

### Payload without `entity_id`
```json
{
  "env": "staging"
}
```

## icg-compliance-eval-errors
The source code defines no explicit error codes or messages for this endpoint.
The endpoint uses standard HTTP error responses from the underlying service (for example, 400 for malformed JSON and 500 for internal failures).

## icg-compliance-eval-antipatterns
- Do not omit `env`. The server rejects requests without `env` (typically HTTP 400).
- Do not send a non-string value for `env` or `entity_id`. Zod schema validation rejects non-string values.
- Do not assume `entity_id` is mandatory. The schema marks `entity_id` as optional for default evaluations.
