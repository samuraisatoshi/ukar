title: "icg.compliance-report — Generate a grouped compliance report for an environment"
namespace: oracle
domain: tools
tags: [compliance, report, icg, environment]
related_tools: [icg.compliance-eval, icg.diff, icg.policy-add, icg.policy-list, icg.policy-deactivate, icg.entity-get, icg.entity-list]
search_phrases:
  - "Generate a compliance report for a given environment with ICG"
  - "How do I get a grouped compliance report using icg.compliance-report?"
  - "ICG tool to produce compliance summary for an environment"

## icg-compliance-report
The `icg.compliance-report` tool creates a grouped compliance report for one environment via HTTP `POST /tools/icg.compliance-report`.
The handler returns the report object directly, with no wrapper object.

`violations` and `warnings` group stored runs by severity, `env`, `domain`, and policy.
The `total` field counts those grouped entries.

Three fields come from the current graph instead of stored runs:
- `invalid_entities` (`entity_id`, `type_id`, `env`, `reasons`): lists unsound entity records. A record is unsound when its `env:type:name` type segment differs from its entity type, or when metadata sets `invalid=true`.
- `not_evaluated` (`env`, `policy_id`, `reason`): lists policies that had nothing to check.
- `notice`: appears when any policy is not evaluated. It states that zero violations do not mean compliance for those policies.

## icg-compliance-report-parameters
| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `env` | string | Yes | Environment identifier for the compliance report. |

## icg-compliance-report-example
### Request
```bash
curl -X POST http://<host>/tools/icg.compliance-report \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod-us-east-1"
      }'
```

### Response (JSON)
Placeholders in `<...>` mark values that the service fills in.
```json
{
  "violations": [],
  "warnings": [
    { "env": "prod-us-east-1", "domain": "<domain>", "policy_id": "<policy id>", "severity": "warning", "count": 1, "details": ["<detail>"] }
  ],
  "total": 1,
  "invalid_entities": [
    {
      "entity_id": "prod-us-east-1:backend_service:d1",
      "type_id": "bigquery_dataset",
      "env": "prod-us-east-1",
      "reasons": ["id \"prod-us-east-1:backend_service:d1\" says type \"backend_service\" but the entity is of type \"bigquery_dataset\""]
    }
  ],
  "not_evaluated": [
    { "env": "prod-us-east-1", "policy_id": "<policy id>", "reason": "<why the policy had nothing to check>" }
  ],
  "notice": "Some policies were not evaluated because the graph holds nothing they apply to; zero violations does not mean compliant for those."
}
```

## icg-compliance-report-errors
The source code defines no explicit error conditions for this endpoint.
Errors come from standard HTTP handling (malformed JSON, missing `env`) or internal server failures.

## icg-compliance-report-antipatterns
- Do not omit `env`. The server rejects requests without `env`.
- Do not send a non-string value for `env`. Validation rejects the request before it reaches the handler.
- Do not use any HTTP method other than POST. Other methods return HTTP 404 or Method Not Allowed.
