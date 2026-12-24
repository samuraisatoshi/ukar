title: "icg.edge-link — Link two entities with a directed, typed edge."
namespace: oracle
domain: tools
tags: [icg, edge, link, graph, entity]
related_tools: []
search_phrases:
  - "How do I link two entities in ICG?"
  - "Create a directed edge between entities using icg.edge-link"
  - "Add a relation between an entity and another in ICG API"
  - "Link entities with metadata using ICG edge-link tool"

## icg-edge-link
The `icg.edge-link` tool creates one directed, typed edge between two existing entities in the ICG graph.
It stores a unique `id`, source entity `from_id`, target entity `to_id`, and `relation_type`.
You can also pass optional key-value pairs in `metadata`.

## icg-edge-link-parameters
| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | Yes | Unique identifier for the new edge. |
| `from_id` | string | Yes | Identifier of the source entity. |
| `to_id` | string | Yes | Identifier of the target entity. |
| `relation_type` | string | Yes | Name or type of the relationship. |
| `metadata` | `Record<string, unknown>` | No | Optional key-value metadata for the edge. |

## icg-edge-link-example
```json
POST /tools/icg.edge-link
Content-Type: application/json

{
  "id": "edge-12345",
  "from_id": "entity-abc",
  "to_id": "entity-def",
  "relation_type": "depends_on",
  "metadata": {
    "created_by": "user42",
    "priority": "high"
  }
}
```
The service creates directed edge `edge-12345` from `entity-abc` to `entity-def` with type `depends_on` and the supplied metadata.
It returns HTTP `200 OK` with a confirmation JSON payload.
The provided source does not define the exact payload fields.

## icg-edge-link-errors
The provided source defines no explicit error responses for this endpoint.
No concrete error conditions, HTTP status codes, or messages appear in the source.

## icg-edge-link-antipatterns
- Do not omit required fields. Payloads missing `id`, `from_id`, `to_id`, or `relation_type` fail schema validation.
- Do not pass unknown entity IDs. Check that `from_id` and `to_id` exist first to avoid invalid graph links.
- Do not use an unregistered `relation_type`. Confirm that the relation type exists in the ICG schema.
