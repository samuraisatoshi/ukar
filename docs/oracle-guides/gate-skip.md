title: "gate.skip — Manually mark a gate as skipped"
namespace: oracle
domain: tools
tags: [gate, skip, manual, ci/cd, workflow]
related_tools: [gate.run, gate.pass, gate.fail]
search_phrases:
  - "how do I skip a gate via the API"
  - "mark a gate as skipped in the kanban system"
  - "manual gate skip request example"
  - "skip gate endpoint usage"

## gate-skip
The **gate.skip** tool records a manual gate skip. It expects a JSON payload containing at least a `gate_id`. The handler validates that `gate_id` is non‑empty; if valid, it responds with a JSON object `{ "status": "skipped", "gate_id": "<provided>" }`. Optional fields such as `justification`, `message`, and `reason` are accepted but ignored by the server logic.

## gate-skip-parameters
| Name           | Type   | Required | Behavior if omitted |
|----------------|--------|----------|----------------------|
| gate_id        | string | yes      | Request rejected with HTTP 400 and message *"gate_id is required"* |
| justification | string | no       | Ignored; not reflected in response |
| message        | string | no       | Ignored; not reflected in response |
| reason         | string | no       | Ignored; not reflected in response |

## gate-skip-example
**Request**

```http
POST /tools/gate.skip HTTP/1.1
Content-Type: application/json

{
  "gate_id": "release-123",
  "justification": "Urgent hot‑fix deployment"
}
```

**Response**

```json
{
  "status": "skipped",
  "gate_id": "release-123"
}
```

A minimal request (only `gate_id`) yields the same response:

```http
POST /tools/gate.skip HTTP/1.1
Content-Type: application/json

{
  "gate_id": "release-123"
}
```

## gate-skip-errors
| Condition                              | HTTP status | Message                     |
|----------------------------------------|-------------|-----------------------------|
| `gate_id` missing or empty after trim   | 400 Bad Request | "gate_id is required"      |

No other error conditions are produced by the current implementation.

## gate-skip-antipatterns
- **Omitting `gate_id`** – the endpoint will reject the request with a 400 error; always provide a non‑empty identifier.
- **Expecting the response to contain `justification`** – the server discards any extra fields; only `status` and `gate_id` are returned.
- **Sending a `reason` expecting it to affect skip status** – `reason` is ignored for skips; it is only validated for `gate.fail`.
- **Using the wrong endpoint path (e.g., `/tools/gate.skip/`)** – the router is registered exactly for `POST /tools/gate.skip`; mismatched paths result in a 404.

<!-- Provenance: Go internal/infra/httpapi/kanban/gate.go; TypeScript ukar-mcp/src/tools/gate.ts -->
