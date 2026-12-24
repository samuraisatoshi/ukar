title: "icg.discover — Discover live GCP resources and reconcile them into the ICG graph"
namespace: oracle
domain: tools
tags: [gcp, discovery, icg, cloud-run, sql, gcs, service-account, pub-sub, dry-run, graph]
related_tools: [icg.import-from-state, icg.entity-refresh-status, icg.graph-view, icg.policy-add]
search_phrases:
  - "How can I discover GCP resources and add them to the ICG graph?"
  - "Run a live discovery of Cloud Run, SQL, GCS, Service Accounts, and Pub/Sub with ICG"
  - "Use icg.discover to get a diff without persisting changes"
  - "What parameters does icg.discover accept for GCP discovery?"

## icg-discover
The `icg.discover` tool discovers live GCP resources and reconciles them into the ICG graph.
It scans Cloud Run, Cloud SQL, Cloud Storage, Service Accounts, and Pub/Sub.

If you omit `project`, the service reads the project from the existing graph.
If you set `dry_run` to `true`, the service returns the diff without saving changes.

## icg-discover-parameters
| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `provider` | enum `"gcp"` | No | Only `"gcp"` is valid today. |
| `project` | string | No | When omitted, the service reads the project from the ICG graph. |
| `env` | string | Yes | Target environment identifier for discovery. |
| `types` | array of strings | No | Optional list of resource types to scan (for example, `["cloudrun","sql"]`). |
| `dry_run` | boolean | No | When `true`, returns the diff without saving changes to the graph. |

## icg-discover-example
```bash
curl -X POST http://localhost:8080/tools/icg.discover \
  -H "Content-Type: application/json" \
  -d '{
        "provider": "gcp",
        "project": "my-gcp-project",
        "env": "prod",
        "types": ["cloudrun","sql","gcs"],
        "dry_run": true
      }'
```
The service defines the JSON response structure.
When `dry_run` is `true`, the response typically includes a diff summary.

## icg-discover-errors
The source code defines no explicit error responses for this endpoint.

## icg-discover-antipatterns
- Do not omit `env`. Validation rejects requests without `env`.
- Do not send an unsupported `provider`. Only `"gcp"` passes validation.
- Do not expect saved graph changes when `dry_run` is `true`. Dry run avoids all writes.
