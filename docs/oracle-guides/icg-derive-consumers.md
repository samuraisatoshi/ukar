title: "icg.derive-consumers — Populate infra graph from workspace manifests"
namespace: oracle
domain: tools
tags: [infra, graph, manifest, consumer, icg, derive]
related_tools: []
search_phrases:
  - "How can I derive consumers from my workspace manifests?"
  - "Populate the infra graph using ICG derive-consumers tool"
  - "What does icg.derive-consumers return?"
  - "How to run icg.derive-consumers for a specific environment"

## icg-derive-consumers
The `icg.derive-consumers` endpoint reads workspace manifests and updates the internal infrastructure graph.
It creates `uses` edges for relationships declared in manifests (for example, a service referencing a secret or config parameter).

The operation is idempotent.
It upserts entities by natural keys and keeps existing entities intact.
It writes no cloud resources and no secret values.

Manifest rules:
- A `static-site` manifest creates a `firebase_hosting_site` entity.
- Every other manifest creates a `service` entity.
- An existing entity keeps its type. So an older `service` entity for a static site stays beside the new entity.
- Masked secret references (`***`) appear as findings and never become entities.

The response returns `env`, `services`, `entities`, `edges`, and `findings`.

## icg-derive-consumers-parameters
| Name | Type | Required | Behavior if omitted |
| --- | --- | --- | --- |
| `env` | string | Yes | Required. Validation fails without it. |
| `workspace_id` | string | No | Uses the workspace from the current request context. |

- `env`: target environment (for example, `dev`, `qa`, `staging`, `prod`).
- `workspace_id`: workspace identifier whose manifests the endpoint reads.

## icg-derive-consumers-example
```bash
curl -X POST http://localhost:8080/tools/icg.derive-consumers \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod",
        "workspace_id": "ws-12345"
      }'
```

Response (JSON):
```json
{
  "env": "prod",
  "services": ["svc-auth", "svc-payment"],
  "entities": ["entity-db", "entity-secret-api-key"],
  "edges": [
    {"source": "svc-auth", "target": "entity-secret-api-key", "type": "uses"},
    {"source": "svc-payment", "target": "entity-db", "type": "uses"}
  ],
  "findings": [
    {"type": "masked_secret", "message": "Secret reference masked in svc-auth manifest"}
  ]
}
```

## icg-derive-consumers-errors
| Condition | HTTP Status | Message |
| --- | --- | --- |
| Missing required `env` field | 400 Bad Request | Validation error stating that `env` is required. |
| Invalid JSON payload | 400 Bad Request | Parsing error for a malformed request body. |
| Internal processing failure (for example, graph write error) | 500 Internal Server Error | Generic error stating the operation failed. |

## icg-derive-consumers-antipatterns
- Do not omit `env`. Schema validation rejects requests without `env`.
- Do not expect stored secret values. The handler processes references only, never secret contents.
- Do not expect entities for masked secrets. Masked secrets (`***`) appear only as findings.
- Do not expect cloud side effects. The endpoint changes only the internal graph.
- Do not assume a missing `workspace_id` triggers an error. An unknown workspace yields no new edges or entities and can return an empty response.
