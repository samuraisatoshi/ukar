title: "icg.fixture-list - List all saved policy test fixtures"
namespace: oracle
domain: tools
tags: [fixture, list, icg, policy, test]
related_tools: []
search_phrases:
  - "How can I get all saved ICG policy test fixtures?"
  - "Show the list of fixture metadata for ICG policy tests"
  - "Get saved fixtures via the icg.fixture-list tool"
  - "List fixtures stored for ICG policy testing"

## icg-fixture-list
The `icg.fixture-list` tool returns a JSON array with metadata for every saved policy test fixture.
Call this tool with `POST /tools/icg.fixture-list`.
The handler calls `svc.FixtureList(ctx)`.
If the service returns `nil`, the tool returns an empty array `[]`.
Successful calls return HTTP `200` with the array payload.
Service errors return HTTP `500` with the error message.

## icg-fixture-list-parameters
This tool accepts no request parameters and no request body.
The service layer fetches all required data internally.

## icg-fixture-list-example
```bash
curl -X POST http://<host>/tools/icg.fixture-list
```

Empty response (HTTP `200`):
```json
[]
```
Non-empty response example (HTTP `200`):
```json
[
  {
    "name": "example-fixture",
    "policy_tested": "policy-123",
    "expected_result": "pass",
    "created_at": "2024-08-22T12:34:56Z"
  }
]
```
The Go type `icgapp.SavedFixtureMeta` defines the exact fields.

## icg-fixture-list-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `svc.FixtureList` returns an error | `500 Internal Server Error` | The error string from the service |

## icg-fixture-list-antipatterns
- **Do not send a request body.** The handler ignores any payload.
- **Do not use HTTP GET.** This endpoint accepts only `POST`. A `GET` request returns `404`.
- **Do not assume fixed field names.** `icgapp.SavedFixtureMeta` defines each item shape. The tool guarantees only an array.
