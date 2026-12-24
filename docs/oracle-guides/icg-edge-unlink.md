---
title: "icg.edge-unlink - Delete one edge from the ICG graph record"
namespace: oracle
domain: tools
tags: [icg, edge, unlink, graph, correction, reason]
related_tools: [icg.edge-link, icg.edge-history, icg.entity-delete, icg.entity-retype, icg.entity-get]
search_phrases:
  - "How do I delete a wrong link between two ICG entities?"
  - "icg.edge-unlink reason second unlink not found"
  - "Undo icg.edge-link in the ICG graph"
---

## icg-edge-unlink
The `icg.edge-unlink` tool deletes one edge from the ICG graph record (`POST /tools/icg.edge-unlink`).
It returns the deleted edge with `id`, `from_id`, `to_id`, and `relation_type`.

It changes only the graph record.
It never deletes the real link between cloud resources.

Edge history remains readable with `icg.edge-history` using the edge ID.
The audit trail records the deletion and your `reason`.
Use this tool to fix a wrong link or clear edges before `icg.entity-delete` without cascade.

## icg-edge-unlink-parameters
- `id` (string, required; alias `edge_id`): edge ID from `icg.edge-link`.
- `reason` (string, required, max 500 characters after trim): explanation stored in edge history.
- `workspace_id` (string, optional): target workspace. Uses the request workspace when omitted.

## icg-edge-unlink-example
```json
POST /tools/icg.edge-unlink
{
  "id": "edge-1",
  "reason": "the dependency was recorded against the wrong service"
}
```
Response (HTTP 200):
```json
{ "id": "edge-1", "from_id": "prod:artifact_registry:c1", "to_id": "prod:backend_service:d1", "relation_type": "depends-on" }
```
Check `icg.edge-history` on `edge-1` to see the deletion and reason.

## icg-edge-unlink-errors
- Missing edge (including a second unlink of the same edge): HTTP 404. Read `icg.edge-history` to confirm instead of retrying.
- Missing `id`: HTTP 400 `id (the edge id) is required`.
- Missing, blank, or overly long `reason`: HTTP 400 `icg: reason is required for a graph correction`.
- Unconfigured correction store or audit trail: HTTP 503 `icg: graph correction is not available`.

## icg-edge-unlink-antipatterns
- Do not unlink edges one by one when the entity itself is wrong. Use `icg.entity-delete` with `cascade` instead.
- Do not expect changes to real cloud links. This tool changes only the graph record.
- Do not retry on HTTP 404. The edge no longer exists.
- Do not send an empty or placeholder `reason`. History stores that text as the only explanation.
