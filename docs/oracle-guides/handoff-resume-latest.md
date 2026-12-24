title: "handoff.resume-latest — Resume the most recent handoff for a workspace"
namespace: oracle
domain: tools
tags: [handoff, resume, latest, workspace, api]
related_tools: [handoff.resume-latest, handoff.generate, handoff.resume]
search_phrases:
  - "how can i get the latest handoff for my workspace"
  - "restore context after clearing memory in a session"
  - "fetch the most recent handoff without an id"
  - "resume latest handoff using the Ukar API"

## handoff-resume-latest
**Overview**  
Handles `POST /tools/handoff.resume-latest`. The handler decodes a JSON payload that may contain `workspace_id`. If omitted, it falls back to the workspace bound to the request via the `X‑Ukar‑Workspace` header (or the server's boot‑time default). It then invokes the domain service `HandoffSvc.ResumeLatest(workspaceID)`. On success the full `handoff.ResumeResult` is returned as JSON. This endpoint is the workspace‑scoped counterpart of `handoff.resume` and is used to restore context in a fresh session without knowing a specific handoff ID.

## handoff-resume-latest-parameters
| Name | Type | Required? | Description |
|------|------|------------|-------------|
| `workspace_id` | string | optional | Identifier of the workspace whose latest handoff should be resumed. If omitted, the handler uses the workspace from the `X‑Ukar‑Workspace` header; if that header is also missing, the boot‑time default workspace is used. An empty value after these fallbacks triggers a `400 Bad Request`. |

## handoff-resume-latest-example
```bash
curl -X POST http://localhost:8080/tools/handoff.resume-latest \
     -H "Content-Type: application/json" \
     -d '{"workspace_id":"my-workspace"}'
```

*Possible successful response (JSON structure defined by `handoff.ResumeResult` in the Go domain layer):*

```json
{
  "id": "abc123",
  "content": "Full handoff content …",
  "metadata": {
    "created_at": "2024-08-15T12:34:56Z",
    "workspace_id": "my-workspace"
  }
}
```

*If the caller relies on the session's bound workspace, the request body can be empty:*

```bash
curl -X POST http://localhost:8080/tools/handoff.resume-latest \
     -H "Content-Type: application/json" \
     -d '{}'
```

## handoff-resume-latest-errors
| Condition | HTTP Status | Message |
|-----------|--------------|---------|
| `workspace_id` (after defaults) is empty | 400 Bad Request | `"workspace_id is required"` |
| No handoff exists for the resolved workspace (`handoff.ErrNotFound`) | 404 Not Found | `"no handoff found for workspace"` |
| Any other error returned by `svc.ResumeLatest` | 500 Internal Server Error | `<error message from service>` |
| JSON payload cannot be decoded (handled by `httputil.DecodeJSON`) | 400 Bad Request | *implementation‑specific error message* |

## handoff-resume-latest-antipatterns
- **Omitting `workspace_id` when the request does not carry `X‑Ukar‑Workspace`.** The handler will reject the call with *workspace_id is required*. Always ensure a workspace is bound either via header or payload.
- **Supplying a non‑existent workspace ID.** The service will respond with *no handoff found for workspace* (404). Verify the workspace exists and has at least one handoff before calling.
- **Expecting a specific handoff ID from this endpoint.** `handoff.resume-latest` never returns an ID supplied by the caller; it always resolves the most recent handoff for the workspace. Use `handoff.resume` when you need to retrieve a handoff by a known ID.
- **Sending additional unexpected fields in the JSON payload.** The decoder will ignore unknown fields, but they add no value and may cause confusion; stick to the defined schema.

<!-- Provenance: Go internal/infra/httpapi/vault/handoff.go; TypeScript ukar-mcp/src/tools/handoff.ts -->
