title: "icg.fixture-save - Save a named policy test fixture for regression tests"
namespace: oracle
domain: tools
tags: [icg, fixture, policy, test, regression]
related_tools: [icg.test-policy, icg.fixture-list]
search_phrases:
  - "How do I save an ICG policy test fixture?"
  - "icg.fixture-save usage example"
  - "Save fixture for ICG regression testing"
  - "Store a policy test fixture via HTTP API"

## icg-fixture-save
The `icg.fixture-save` tool saves a policy test fixture under a given name for regression tests.
Send a JSON payload with the fixture data, the policy ID, and the expected result (`"pass"` or `"fail"`).
On success, the tool returns HTTP `200` with the saved fixture name.

## icg-fixture-save-parameters
| Parameter | Type | Required | Allowed values / notes |
|-----------|------|----------|------------------------|
| `name` | string | Yes | Non-empty identifier for the saved fixture. |
| `policy_tested` | string | Yes | Non-empty identifier of the policy under test. |
| `expected_result` | string (enum) | Yes | Must be `"pass"` or `"fail"`. |
| `fixture` | object (record) | Yes | Key-value map (`{ [key: string]: any }`) for policy fixture data. |

## icg-fixture-save-example
### Successful request
```bash
curl -X POST http://localhost:8080/tools/icg.fixture-save \
  -H "Content-Type: application/json" \
  -d '{
        "name": "allow-http-from-vpc",
        "policy_tested": "allow-http",
        "expected_result": "pass",
        "fixture": {
          "source_ip": "10.0.0.5",
          "destination_port": 80,
          "protocol": "tcp"
        }
      }'
```

**Response (200 OK)**
```json
{
  "saved": "allow-http-from-vpc"
}
```

### Error request (missing required field)
```bash
curl -X POST http://localhost:8080/tools/icg.fixture-save \
  -H "Content-Type: application/json" \
  -d '{
        "policy_tested": "allow-http",
        "expected_result": "pass",
        "fixture": {}
      }'
```

**Response (400 Bad Request)**
```json
{
  "error": "name and policy_tested are required"
}
```

## icg-fixture-save-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| Invalid JSON body | `400` (`httputil.DecodeJSON`) | Error message from the JSON decoder |
| `name` or `policy_tested` is empty | `400` | `"name and policy_tested are required"` |
| `expected_result` is not `"pass"` or `"fail"` | `400` | `"expected_result must be 'pass' or 'fail'"` |
| `svc.FixtureSave` returns an error | `500` | Error string (`err.Error()`) |

## icg-fixture-save-antipatterns
- **Do not omit required fields.** Missing `name`, `policy_tested`, or `expected_result` causes a `400` error.
- **Do not pass an invalid `expected_result`.** Values other than `"pass"` or `"fail"` return `400`.
- **Do not send malformed JSON.** Decoding fails before validation and returns `400`.
- **Do not expect extra fields in the success response.** The endpoint returns only `{ "saved": "<name>" }`.
- **Do not pass a non-object for `fixture`.** The TypeScript schema expects a record. Wrong shapes can cause downstream errors in `icgapp.PolicyFixture`.
