title: "icg.policy-list - List policies with optional domain, severity, or active filters"
namespace: oracle
domain: tools
tags: [icg, policy, list, domain, severity, active]
related_tools: ["icg.policy-add", "icg.policy-deactivate"]
search_phrases:
  - "How do I list policies in ICG?"
  - "Show active policies for a domain"
  - "Get policies filtered by severity"
  - "List only active ICG policies"

## icg-policy-list
The `icg.policy-list` endpoint returns the policies stored in the ICG system.
Callers can filter the result with `domain`, `severity`, and `active_only`.
If callers omit all filters, the endpoint returns every policy.

## icg-policy-list-parameters
| Parameter | Type | Required | Effect when omitted |
|-----------|------|----------|---------------------|
| `domain` | string | No | Does not filter by domain. Returns policies from all domains. |
| `severity` | string | No | Does not filter by severity. Returns policies of all severities. |
| `active_only` | boolean | No | Returns both active and inactive policies. Set to `true` to return only active policies. |

## icg-policy-list-example
```bash
curl -X POST http://<host>/tools/icg.policy-list \
  -H "Content-Type: application/json" \
  -d '{
        "domain": "production",
        "severity": "high",
        "active_only": true
      }'
```

The response returns a JSON list of policy objects that match the filters.
The ICG API defines the exact policy object schema elsewhere.

## icg-policy-list-errors
The provided source defines no explicit error codes.
The surrounding API framework handles errors with generic HTTP error responses.

## icg-policy-list-antipatterns
- Do not send unknown fields. The handler recognizes only `domain`, `severity`, and `active_only`.
- Extra fields can be ignored or rejected by API middleware.
- Do not send wrong data types. Use strings for `domain` and `severity`, and a boolean for `active_only`.
- Invalid types cause schema validation errors, for example from Zod.
- Do not assume filters are mandatory. Omitting all filters returns the complete policy set, which can be large.
