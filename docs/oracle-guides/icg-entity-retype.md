---
title: "icg.entity-retype — Change the type of an ICG entity by replacement"
namespace: oracle
domain: tools
tags: [icg, entity, retype, type, graph, correction, reason]
related_tools: [icg.entity-get, icg.entity-register, icg.entity-delete, icg.edge-unlink, icg.type-list, icg.relation-list]
search_phrases:
  - "How do I change the type of an ICG entity?"
  - "icg.entity-retype new_id edges move reason"
  - "An ICG entity was registered with the wrong type"
---

## icg-entity-retype
The **icg.entity-retype** tool changes the type of an entity by replacement (POST `/tools/icg.entity-retype`):
the entity gets a new id, because the id carries the type, and its edges and children move to it in one
transaction. Edges keep their ids and are re-pointed, children get the new id as their parent, and the old id
stops existing. The compliance status of the new entity starts as unknown, since the old evaluation described
another type. Only the graph record changes, never the cloud resource.

## icg-entity-retype-parameters
`id` (string, required) is the current id and `type_id` (string, required) is the new type, which must be
registered (see icg.type-list). `new_id` (string, optional) is the id after the change: it may be left out only
when the current id is shaped `env:type:name`, in which case the type segment is swapped; when given it must
differ from the current id and, if shaped `env:type:name`, carry the new type. `reason` (string, required, at
most 500 characters after trimming) is recorded in the history. `workspace_id` (string, optional) selects the
workspace. The answer lists `edges_moved` and `children_moved`.

## icg-entity-retype-example
```json
POST /tools/icg.entity-retype
{
  "id": "prod:backend_service:d1",
  "type_id": "bigquery_dataset",
  "new_id": "prod:bigquery_dataset:d1",
  "reason": "registered as the wrong type"
}
```
*Expected behavior*: status `200`; the old id is gone, the new id exists with the new type and its edges point at it.
```json
{
  "old_id": "prod:backend_service:d1",
  "new_id": "prod:bigquery_dataset:d1",
  "type_id": "bigquery_dataset",
  "edges_moved": [
    { "id": "edge-2", "from_id": "prod:artifact_registry:c1", "to_id": "prod:bigquery_dataset:d1", "relation_type": "depends-on" }
  ],
  "children_moved": []
}
```

## icg-entity-retype-errors
A missing `id` or `type_id` answers 400 `id and type_id are required`; a type that is not registered, an entity
already of that type, a `new_id` whose type segment names another type, and an id that is not shaped
`env:type:name` without a `new_id` also answer 400. A `new_id` equal to the current id answers 409. An unknown
entity answers 404, and a missing, blank or over-long `reason` answers 400 `icg: reason is required for a graph
correction`. A core without the correction store or the audit trail configured answers 503.

## icg-entity-retype-antipatterns
Do not use icg.entity-retype to rename an entity or to move it between environments, it changes the type only.
Do not delete and register again to change a type, because the edges and children would be lost; retype moves
them. Do not keep using the old id after the change: callers that hold it must switch to the new id. Check
icg.relation-list first when the entity has edges, since an edge whose relation type does not allow the new type
makes the change fail.
