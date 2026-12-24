---
title: "icg.entity-delete - Delete an entity from the ICG graph record"
namespace: oracle
domain: tools
tags: [icg, entity, delete, graph, correction, cascade, reason]
related_tools: [icg.entity-register, icg.entity-get, icg.entity-list, icg.edge-unlink, icg.entity-retype, icg.entity-history]
search_phrases:
  - "How do I delete an incorrect entity from the ICG graph?"
  - "icg.entity-delete cascade reason blocks deletion while edges remain"
  - "Delete an ICG entity and detach its children"
---

## icg-entity-delete
The `icg.entity-delete` tool deletes one entity from the ICG graph record.
Call this tool with `POST /tools/icg.entity-delete`.
This tool changes only the graph record.
It does not delete the real cloud resource.
Without `cascade`, the tool returns `409` while the entity has edges or children.
With `cascade=true`, the tool deletes the edges and detaches the children.
Detached children stay in the graph with no parent.
Every call must include a `reason` value.
The tool writes `reason` to the history of the entity and each deleted edge.
Read that history with `icg.entity-history` and `icg.edge-history`.

## icg-entity-delete-parameters
- `entity_id` (string, required): Names the entity to delete. The tool also accepts the alias `id`.
- `reason` (string, required): Explains the graph correction. The value has a limit of 500 characters after trimming. The tool writes it to the history.
- `cascade` (boolean, optional, default `false`): Deletes edges of the entity and detaches its children. Without it, the tool returns `409` when edges or children exist.
- `workspace_id` (string, optional): Selects the workspace. Without it, the tool uses the workspace of the request.

The response contains `edges_removed` and `children_detached`.

## icg-entity-delete-example
```json
POST /tools/icg.entity-delete
{
  "entity_id": "prod:artifact_registry:c1",
  "reason": "registered by mistake, the resource never existed",
  "cascade": true
}
```
Expected result: HTTP `200` with the deletion report.
The edge does not exist anymore, and `icg.entity-list` does not return the entity.
```json
{
  "entity_id": "prod:artifact_registry:c1",
  "edges_removed": [
    { "id": "edge-1", "from_id": "prod:artifact_registry:c1", "to_id": "prod:backend_service:d1", "relation_type": "depends-on" }
  ],
  "children_detached": []
}
```

## icg-entity-delete-errors
- HTTP `409`: Edges or children still exist and `cascade` is `false`. Unlink edges with `icg.edge-unlink` first, or set `cascade=true`.
- HTTP `400`: `reason` is missing, blank, or too long. Error text: `icg: reason is required for a graph correction`.
- HTTP `400`: `entity_id` is missing. Error text: `entity_id is required`.
- HTTP `404`: The entity does not exist.
- HTTP `503`: The core has no correction store or audit trail. Error text: `icg: graph correction is not available`. The tool blocks deletion when it cannot record the change.

## icg-entity-delete-antipatterns
- Do not use `icg.entity-delete` to retire a real cloud resource. Only the graph record changes. The cloud resource keeps running.
- Do not pass `cascade=true` by habit. Detached children lose their parent link. Check `icg.entity-list` for children first.
- Do not delete an entity to change its type. Deletion drops its edges. Use `icg.entity-retype` instead to keep edges.
- Do not use an empty or placeholder `reason`. The history keeps `reason` as the only explanation.
