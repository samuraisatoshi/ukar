title: "vault.dedup-status — Poll async deduplication batch status"
namespace: oracle
domain: tools
tags: [vault, dedup, status, async, job]
related_tools: [vault.dedup-status, vault.dedup-async, vault.dedup-apply, vault.dedup-cancel]
search_phrases:
  - "How do I check the status of a vault deduplication job?"
  - "Get progress of a vault dedup batch by job_id"
  - "Retrieve proposals from a vault deduplication run"
  - "What is the current state of a vault.dedup-status request?"

## vault-dedup-status

`vault.dedup-status` queries the current state of a deduplication batch from `vault.dedup-async`. Pass either `job_id` or `workspace_id`.

The handler returns a JSON payload matching `vaultDedupStatusResp`. It includes job status, progress counters, deduplication proposals, any error message, start timestamp, and completion timestamp.

## vault-dedup-status-parameters

| Parameter | Type | Required | Behavior if omitted or invalid |
|-----------|------|----------|--------------------------------|
| `job_id` | string | optional (provide `job_id` or `workspace_id`) | Returns 400 Bad Request (`"job_id or workspace_id is required"`) when both fields are empty. |
| `workspace_id` | string | optional (provide `job_id` or `workspace_id`) | Shares the same check as `job_id`. Omitting both returns 400 Bad Request. |

## vault-dedup-status-example

### Request (cURL)

```bash
curl -X POST http://localhost:8080/tools/vault.dedup-status \
  -H "Content-Type: application/json" \
  -d '{"job_id":"123e4567-e89b-12d3-a456-426614174000"}'
```

### Successful Response (HTTP 200)

```json
{
  "job_id": "123e4567-e89b-12d3-a456-426614174000",
  "workspace_id": "my-workspace",
  "status": "running",
  "progress": {
    "chunks_scanned": 342,
    "docs_scanned": 57
  },
  "proposals": [
    {
      "doc_a": "doc-001",
      "doc_b": "doc-045",
      "source_a": "path/to/doc-001.md",
      "source_b": "path/to/doc-045.md",
      "score_embedding": 0.87,
      "secoes_coincidentes": ["section 1", "section 3"],
      "acao_sugerida": "merge",
      "rationale": "High overlap in content",
      "needs_judgment": false
    }
  ],
  "error": null,
  "started_at": "2024-08-01T14:32:10Z",
  "finished_at": null
}
```

### Error Response — Missing identifiers (HTTP 400)

```json
{
  "error": "job_id or workspace_id is required"
}
```

### Error Response — Job not found (HTTP 404)

```json
{
  "error": "job not found"
}
```

## vault-dedup-status-errors

| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| Both `job_id` and `workspace_id` are empty | 400 Bad Request | `"job_id or workspace_id is required"` |
| No job matches `job_id` or `workspace_id` | 404 Not Found | `"job not found"` |
| Malformed JSON body | 400 Bad Request | Error from `httputil.DecodeJSON` |

## vault-dedup-status-antipatterns

- Do not send `GET` requests. The endpoint accepts `POST` only and returns 404 on `GET`.
- Do not omit both identifiers. Empty body or `{}` returns 400. Always pass `job_id` or `workspace_id`.
- Do not use camelCase field names (`jobId` or `workspaceId`). Use snake_case (`job_id` and `workspace_id`).
- Do not poll at high frequency. Use exponential backoff in clients to avoid server load.

<!-- Provenance: internal/infra/httpapi/vault/vaultdedup_async.go, ukar-mcp/src/tools/vault_navigation.ts -->
