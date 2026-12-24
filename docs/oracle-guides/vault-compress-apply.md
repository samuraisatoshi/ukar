title: "vault.compress-apply — Apply a computed vault_compress proposal"
namespace: oracle
domain: tools
tags: [vault, compress, apply, async, proposal, git-backup]
related_tools: [vault.compress-apply, vault.compress-async, vault.compress-async-status]
search_phrases:
  - "How do I apply a vault compress proposal?"
  - "Apply compress-async job in vault"
  - "Confirm vault.compress-apply write"
  - "Why does vault.compress-apply return 422"

## vault-compress-apply

`vault.compress-apply` is an HTTP POST endpoint (`/tools/vault.compress-apply`). It finalizes a computed vault compression proposal. Send `job_id` (from `vault.compress-async`) and `confirm: true`. The handler decodes JSON, validates fields, and calls the internal `Applier` to write changes to the repository.

On success, it returns HTTP 200 with `job_id` and per-document results. Each document entry reports apply status, item count, and any error. The endpoint writes nothing unless `confirm` is `true`, which prevents accidental modifications.

## vault-compress-apply-parameters

| Parameter | Type   | Required | Behavior if missing or invalid |
|-----------|--------|----------|--------------------------------|
| `job_id`  | string | yes      | Returns 400 Bad Request with `job_id is required`. |
| `confirm` | bool   | yes      | Returns 422 Unprocessable Entity with `confirm must be true to apply a vault_compress proposal` when `false` or omitted. |

## vault-compress-apply-example

### Request

```bash
curl -X POST http://localhost:8080/tools/vault.compress-apply \
  -H "Content-Type: application/json" \
  -d '{
        "job_id": "c3f9a1b2-7e4d-4f9a-8c1e-9b2d3e4f5a6b",
        "confirm": true
      }'
```

### Successful Response (HTTP 200)

```json
{
  "job_id": "c3f9a1b2-7e4d-4f9a-8c1e-9b2d3e4f5a6b",
  "docs": [
    {
      "path": "src/util/helpers.go",
      "applied": true,
      "items_applied": 3
    },
    {
      "path": "src/main.go",
      "applied": false,
      "items_applied": 0,
      "error": "file is read-only"
    }
  ]
}
```

## vault-compress-apply-errors

| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `job_id` missing | 400 Bad Request | `job_id is required` |
| `confirm` is `false` or omitted | 422 Unprocessable Entity | `confirm must be true to apply a vault_compress proposal` |
| Unknown `job_id` | 404 Not Found | Content of `vaultcompress.ErrJobNotFound` |
| Job exists but not finished | 409 Conflict | Content of `vaultcompress.ErrJobNotDone` |
| Other internal failure | 500 Internal Server Error | Error string from the applier |

## vault-compress-apply-antipatterns

- Do not omit `confirm` or set it to `false`. The handler rejects the request with 422 and writes nothing.
- Do not call this endpoint before the async compression job finishes. It returns 409 Conflict (`ErrJobNotDone`).
- Do not pass a wrong or stale `job_id`. It returns 404 Not Found (`ErrJobNotFound`).
- Do not assume writes occur on error responses. Any error means the handler made zero file changes.

<!-- Provenance: internal/infra/httpapi/vault/vaultcompressasync.go, ukar-mcp/src/tools/vault_navigation.ts -->
