title: "icg.edge-history — Return the immutable audit trail for an ICG edge"
namespace: oracle
domain: tools
tags: [icg, edge, history, audit, trace]
related_tools: []
search_phrases:
  - "How can I get the audit trail for a specific ICG edge?"
  - "Show recent changes for an edge in ICG, newest first"
  - "Retrieve edge history with optional limit and since filter in ICG"

## icg-edge-history
The `icg.edge-history` tool returns the immutable audit trail for one ICG edge.
It orders entries from newest to oldest.

Use optional `limit` to cap the number of returned records.
Use optional `since` to filter entries newer than an RFC3339 timestamp.

## icg-edge-history-parameters
- `edge_id` (string, required): edge identifier for the history query. The request fails if you omit it.
- `limit` (integer, optional): maximum number of history entries to return. If omitted, the service can return all entries.
- `since` (string, optional): RFC3339 timestamp. Returns only entries newer than this timestamp.

## icg-edge-history-example
```bash
curl -X POST https://api.example.com/tools/icg.edge-history \
  -H "Content-Type: application/json" \
  -d '{
        "edge_id": "edge-1234abcd",
        "limit": 50,
        "since": "2024-01-01T00:00:00Z"
      }'
```
The provided source does not define the exact response schema.
The endpoint typically returns a JSON array of audit records, newest first.

## icg-edge-history-errors
The provided source shows no explicit error handling.
Schema validation errors (such as missing `edge_id`) typically return HTTP 400.

## icg-edge-history-antipatterns
- Do not omit `edge_id`. The schema marks `edge_id` as required and rejects payloads without it.
- Do not send a non-integer `limit`. Floats and strings fail validation.
- Do not send an invalid `since` timestamp. Use RFC3339 format, or parsing and validation can fail.
