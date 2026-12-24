title: "icg.entity-refresh-status - Collect live Cloud Run status for one ICG entity"
namespace: oracle
domain: tools
tags: [icg, live-status, cloud-run, gcloud, observed]
related_tools: [icg.entity-refresh-status, icg.entity-get, icg.entity-update]
search_phrases:
  - "how do I refresh live status for an ICG entity"
  - "icg.entity-refresh-status gcloud run services describe"
  - "_observed _observed_at metadata icg"
  - "does icg.entity-refresh-status diff against terraform"

## icg-entity-refresh-status
The `icg.entity-refresh-status` tool collects live status for one ICG entity.
It runs `gcloud run services describe` (CD-ICG-LIVE-STATUS-COLLECT, Cloud Run PoC).
The tool writes the result to `Metadata._observed` with an `_observed_at` RFC3339 timestamp.
It uses the normal `UpdateEntity` path.
Secret-guard redaction and the audit trail apply automatically.
Scope for v1 is an on-demand snapshot of one entity.
The tool does not diff observed state against declared Terraform state.
The Go handler existed since its original card.
Card CD-ORACLE-STALE-BACKLOG-CLEANUP-T07 wired it into MCP.

## icg-entity-refresh-status-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `entity_id` | string | yes | ID of the entity to refresh. Missing or empty value returns `400 Bad Request`. |

## icg-entity-refresh-status-example
```bash
curl -X POST http://127.0.0.1:6583/tools/icg.entity-refresh-status \
  -H "Content-Type: application/json" \
  -d '{"entity_id":"cloudrun-svc-1"}'
# -> 200 { ...entity fields..., "metadata": { "_observed": {...gcloud describe fields...}, "_observed_at": "2026-08-22T23:00:00Z" } }
```

## icg-entity-refresh-status-errors
| Condition | HTTP Status |
|-----------|-------------|
| `entity_id` missing or empty | `400 Bad Request` (`"entity_id is required"`) |
| Entity does not exist | Mapped via `icgErr` (`404` class) |
| `gcloud run services describe` fails (service missing, wrong entity type, auth error, or network error) | Mapped via `icgErr` with the underlying error text |

## icg-entity-refresh-status-antipatterns
- **Do not expect a diff against Terraform state.** v1 stores only the raw observed snapshot. Compare declared and observed fields manually.
- **Do not call this tool in a loop as a health check.** Each call runs `gcloud` and adds network latency. It is an on-demand PoC tool, not a polling tool.
- **Do not assume `_observed` works for non-Cloud-Run entities.** The v1 `CloudRunLiveStatusReader` supports only Cloud Run services. Other entity types have no live-status backend yet.

<!-- Provenance: Go source internal/infra/httpapi/icg/handler_entity_refresh_status.go, internal/app/icg/live_status_service.go, internal/infra/gcp/cloudrun_live_status_reader.go; TypeScript source ukar-mcp/src/tools/icg.ts -->
