title: "gate.pass - Manually mark a gate as passed"
namespace: oracle
domain: tools
tags: [gate, pass, manual, workflow]
related_tools: [gate.run, gate.fail, gate.skip]
search_phrases:
  - "How to manually pass a gate via the API"
  - "Mark a gate as passed with gate.pass"
  - "Submit a gate pass request with gate_id"

## gate-pass
The **gate.pass** tool records a manual pass for the gate matching `gate_id`.
It verifies that `gate_id` exists and contains text.
Then it returns a JSON payload with status `"passed"` and the supplied `gate_id`.
The handler performs no extra processing, side effects, or checks on `message`.

## gate-pass-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `gate_id` | string | yes | Identifier of the gate to mark as passed. Cannot be empty. |
| `message` | string | no | Optional text (such as an evidence reference or note) attached to the pass. |

## gate-pass-example
**Request**

```bash
curl -X POST http://<host>/tools/gate.pass \
  -H "Content-Type: application/json" \
  -d '{
        "gate_id": "build-123",
        "message": "All checks approved"
      }'
```

**Response (200 OK)**

```json
{
  "status": "passed",
  "gate_id": "build-123"
}
```

If you omit `message`, the response does not change. The request requires only `gate_id`.

## gate-pass-errors
| Condition | HTTP Status | Message |
|---|---|---|
| `gate_id` absent or empty | 400 Bad Request | `"gate_id is required"` |

The handler produces no other error responses.

## gate-pass-antipatterns
- **Omit `gate_id`:** The endpoint rejects the request with 400. Supply a gate identifier.
- **Send unrelated fields:** The handler ignores extra fields, which only add payload size. Send only `gate_id` and optional `message`.
- **Expect validation of `message`:** The handler accepts any string without inspection. Validate `message` in the caller if needed.

<!-- Provenance: Go internal/infra/httpapi/kanban/gate.go; TypeScript ukar-mcp/src/tools/gate.ts -->
