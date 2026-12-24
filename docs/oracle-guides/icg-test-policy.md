title: "icg.test-policy - Test a policy against a fixture"
namespace: oracle
domain: tools
tags: [icg, policy, test, fixture, regression]
related_tools: [icg.fixture-save, icg.fixture-list]
search_phrases:
  - "How do I test an ICG policy with a fixture?"
  - "Run all saved ICG policy fixtures"
  - "icg.test-policy API usage example"
  - "Error when policy_id is missing in icg.test-policy"

## icg-test-policy
The `icg.test-policy` endpoint tests one ICG policy against a fixture.
- If `fixture_name` is `"*"`, the handler runs regression mode and calls `TestPolicyAll` against all saved fixtures. It returns a summary.
- In normal mode, supply a `fixture` object. The handler calls `TestPolicy` with `policy_id` and `fixture`, and returns the test result.
- Validation errors return HTTP 400. Service errors return HTTP 500.

## icg-test-policy-parameters
| Parameter | Type | Required | Notes |
|-----------|------|----------|-------|
| `policy_id` | string | Yes | Identifier of the policy to test. |
| `fixture` | object (`icgapp.PolicyFixture` JSON) | No | Required unless `fixture_name` is `"*"`. |
| `fixture_name` | string | No | Set to `"*"` to run all saved fixtures. The handler ignores other values and still requires `fixture`. |

## icg-test-policy-example
### Normal test (single fixture)
```bash
curl -X POST http://localhost:8080/tools/icg.test-policy \
  -H "Content-Type: application/json" \
  -d '{
        "policy_id": "policy-123",
        "fixture": { "user": "alice", "action": "read" }
      }'
```
The expected response (HTTP 200) is the JSON object `icgapp.PolicyTestResult`. The implementation defines the exact fields.

### Regression test (all saved fixtures)
```bash
curl -X POST http://localhost:8080/tools/icg.test-policy \
  -H "Content-Type: application/json" \
  -d '{
        "policy_id": "policy-123",
        "fixture_name": "*"
      }'
```
The expected response (HTTP 200) is the JSON object `icgapp.PolicyTestSummary`.

## icg-test-policy-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `policy_id` missing or empty | 400 Bad Request | `"policy_id is required"` |
| `fixture` missing and `fixture_name` not `"*"` | 400 Bad Request | `"fixture is required (or set fixture_name=* for regression run)"` |
| Service error in `TestPolicy` or `TestPolicyAll` | 500 Internal Server Error | Service error message (`err.Error()`) |
| Invalid JSON body | 400 Bad Request | Handled by `httputil.DecodeJSON` (details not exposed) |

## icg-test-policy-antipatterns
- Do not omit `policy_id`. The handler rejects the request before processing.
- Do not send both `fixture` and `fixture_name: "*"`. The handler runs regression mode and ignores `fixture`.
- Do not set `fixture_name` to any value other than `"*"`. The handler ignores other values and still requires `fixture`.
- Do not send an empty JSON object. Missing required fields cause 400 errors.
