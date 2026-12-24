title: ICG change history - entity and edge audit trail tools
domain: tools
search_phrases:
  - icg entity history edge history audit trail change log
  - infrastructure control graph who changed what when actor session
  - icg.entity-history icg.edge-history before after occurred_at

## icg.entity-history

The `icg.entity-history` tool returns the immutable audit trail for one ICG entity.
It returns events newest first, with `op` (`created` or `updated`), `before`/`after` snapshots, `actor`, and `occurred_at`.
Here, `actor` is the A2A session ID that made the change.
`icg.entity-register` and `icg.entity-update` record these events automatically (EP-113 W2).
This tool is read-only.
Use it for compliance audits, manual rollback, and drift checks.

## icg.entity-history-parameters

- `entity_id` (string, required): ID of the entity (for example, `"prod:bucket:assets"`).
- `limit` (int, optional): Maximum number of events to return. Store default is `100`.
- `since` (string, optional): RFC3339 timestamp (for example, `"2026-07-01T00:00:00Z"`). Keeps events with `occurred_at >= since` from the limited recent window.

The tool returns `{events: [{id, entity_id, op, before, after, actor, occurred_at}]}`.

## icg.entity-history-example

Call `icg.entity-history` with `entity_id="prod:bucket:assets"`, `limit=20`, and `since="2026-07-01T00:00:00Z"`.
The tool returns `{events: [{id, entity_id: "prod:bucket:assets", op: "updated", before: {...}, after: {...}, actor: "session-abc", occurred_at: "2026-07-10T14:22:00Z"}, ...]}` newest first.

## icg.entity-history-errors

- Empty `entity_id`: HTTP `400` with `"entity_id is required"`.
- Invalid `since` format: HTTP `400` with `"since must be RFC3339"`.
- Missing audit trail (`EventStore` is `nil`): HTTP `200` with `events=[]`. This is not an error.
- Database failure: HTTP `500`.

## icg.entity-history-antipatterns

- Do not use `icg.entity-history` to read current state. Use `icg.entity-get` instead. History stores mutations, not live state.
- Do not rely on `since` for deep pagination. It filters inside the newest-first `limit` window. Increase `limit` to scan older events.
- `icg.entity-delete` writes an `Op=deleted` event with a `before` snapshot. After deletion, use `icg.entity-history` for audits because `icg.entity-get` returns `404`.

## icg.edge-history

The `icg.edge-history` tool returns the immutable audit trail for one ICG edge.
It works like `icg.entity-history` and returns events newest first.
Each event includes `op=created`, the `after` snapshot, `actor`, and `occurred_at`.
`icg.edge-link` records these events automatically (EP-113 W2).
Use this tool to audit who created a relation and when.

## icg.edge-history-parameters

- `edge_id` (string, required): ID of the edge.
- `limit` (int, optional): Maximum number of events to return. Store default is `100`.
- `since` (string, optional): RFC3339 timestamp. Keeps events with `occurred_at >= since` from the limited recent window.

The tool returns `{events: [{id, edge_id, op, before, after, actor, occurred_at}]}`.

## icg.edge-history-example

Call `icg.edge-history` with `edge_id="edge-123"` and `limit=10`.
The tool returns `{events: [{id, edge_id: "edge-123", op: "created", after: {from_id, to_id, relation_type}, actor: "session-xyz", occurred_at: "2026-07-09T09:00:00Z"}]}`.

## icg.edge-history-errors

- Empty `edge_id`: HTTP `400` with `"edge_id is required"`.
- Invalid `since` format: HTTP `400` with `"since must be RFC3339"`.
- Missing audit trail (`EventStore` is `nil`): HTTP `200` with `events=[]`.
- Database failure: HTTP `500`.

## icg.edge-history-antipatterns

- Do not query `icg.edge-history` with an `entity_id`. Use `icg.entity-history` instead. Edge queries stay scoped to `edge_id`.
- Do not treat empty history as an error. Edges created before EP-113 or without audit return `events=[]`.
