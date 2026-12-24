title: "icg.relation-register - Register a directed relation type between entity types"
namespace: oracle
domain: tools
tags: [icg, relation, register, graph, api, entity]
related_tools: [icg.type-register, icg.type-list, icg.entity-register, icg.entity-get, icg.edge-link]
search_phrases:
  - "How do I register a new relation type in ICG?"
  - "API call to create a directed relation between entity types"
  - "icg.relation-register endpoint usage example"

## icg-relation-register
The `icg.relation-register` endpoint registers a new directed relation type between ICG entity types.
It accepts HTTP `POST` requests at `/tools/icg.relation-register`.
The JSON payload must match the Zod schema in the TypeScript tool definition.
The schema requires `id` and `label`.
Optional fields restrict source types (`from_types`), target types (`to_types`), and `cardinality`.

## icg-relation-register-parameters
| Parameter | Type | Required | Behavior when omitted |
|-----------|------|----------|-----------------------|
| `id` | string | Yes | Validation fails. |
| `label` | string | Yes | Validation fails. |
| `from_types` | array of strings | No | Does not restrict source entity types. |
| `to_types` | array of strings | No | Does not restrict target entity types. |
| `cardinality` | string | No | Does not apply a cardinality limit. |

## icg-relation-register-example
```bash
curl -X POST http://<host>/tools/icg.relation-register \
  -H "Content-Type: application/json" \
  -d '{
        "id": "depends_on",
        "label": "Depends On",
        "from_types": ["service", "application"],
        "to_types": ["database", "queue"],
        "cardinality": "one-to-many"
      }'
```

The provided source files do not define the exact response format.
Check the returned HTTP status code and body for success or error details.

## icg-relation-register-errors
The source code does not define explicit error handling for this endpoint.
Validation errors and service failures return standard HTTP errors, such as `400 Bad Request` or `500 Internal Server Error`.
The source snippets document no specific error codes.

## icg-relation-register-antipatterns
- Do not omit required fields. Sending a payload without `id` or `label` fails validation with `400`.
- Do not send empty arrays for `from_types` or `to_types`. An empty array can block all valid types. Omit the field for no restriction.
- Do not send unsupported `cardinality` values. The schema accepts any string, but unknown values can cause downstream errors. Use only cardinality values from your ICG policy.
