title: "ICG discovery — Use ICG as a CMDB for GCP (import-from-state and discover)"
domain: tools
search_phrases:
  - "How to use ICG as a CMDB for GCP infrastructure discovery"
  - "Import GCP resources into the ICG graph from terraform state or cloud asset inventory"
  - "icg.import-from-state and icg.discover idempotent reconciliation"
  - "Populate the Ukar CMDB with live GCP cloud resources"

## icg.import-from-state
Entry point: to create or change new resources, start with the `icg-lifecycle` wizard (declare-first route).
Declare resources in the graph before you create them in the cloud.

This guide covers the brownfield and drift route.
Use `icg.import-from-state` (`tfstate` or CAI) or `icg.discover` (live) in two cases:
- Infrastructure already exists and must enter the graph.
- You want to reconcile or audit drift (cross-check).

Discovery is not the first step for new resources.
Creating a cloud resource first and registering it later is an anti-pattern. See `icg-lifecycle`.

`icg.import-from-state` is the preferred discovery source in ICG (W0 of `EP-112`).
It imports entities from structured artifacts before you make per-type API calls.
It is cheaper and more complete than listing resources by type.
Use it to bootstrap the CMDB and whenever a `tfstate` or CAI export exists.

It supports two `source` values:
- `"terraform"`: parses a `terraform.tfstate` JSON file (`resources[]` with `mode=managed`).
- `"cai"`: parses a GCP Cloud Asset Inventory NDJSON export (one line per asset with `asset_type` and `resource.data`).

The tool maps each supported resource to an `icg.Entity` with a deterministic ID.
It runs an idempotent upsert into the target `env` graph.

## icg.import-from-state-parameters
- `source` (string, required): `"terraform"` or `"cai"`.
- `path` (string, required): absolute local file path or `gs://` URI (fetched via `gsutil cp`).
- `env` (string, required): target graph environment (`dev`, `staging`, `prod`, and similar).
- `dry_run` (bool, optional, default `false`): when `true`, returns `{new, updated, unchanged, types_skipped}` without saving. When `false`, upserts entities and sets `persisted=true`.

Mapped GCP types: `bucket`, `service_account`, `network`, `subnet`, `secret`, `cloud_run`, `cloud_sql`, `pubsub_topic`.
Unmapped types appear in `types_skipped` and do not fail the import.

## icg.import-from-state-example
Run a dry-run Terraform import:
```text
icg.import-from-state source="terraform" path="/infra/prod/terraform.tfstate" env="prod" dry_run=true
```
Example output:
```json
{
  "source": "terraform",
  "env": "prod",
  "parsed": 12,
  "new": [{ "id": "prod:bucket:assets", "type_id": "bucket", "name": "assets" }],
  "updated": [],
  "unchanged": 0,
  "types_skipped": ["google_bigquery_dataset"],
  "persisted": false
}
```
Repeat with `dry_run=false` to save changes (`persisted: true`).

For Cloud Asset Inventory, export first and then import:
```bash
gcloud asset export --project P --content-type=RESOURCE --output-path=gs://bkt/cai.json
```
Then run `icg.import-from-state source="cai" path="gs://bkt/cai.json" env="prod"`.

## icg.import-from-state-errors
- Empty `source`, `path`, or `env`: HTTP 400.
- Unknown `source` (not `terraform` or `cai`): HTTP 400.
- Missing file: HTTP 404.
- Malformed JSON or NDJSON: HTTP 400 (`"invalid terraform state JSON"` or `"invalid CAI NDJSON at line N"`).
- Unreachable `gs://` URI (`gsutil` error): HTTP 500.
- Database error: HTTP 500.

## icg.import-from-state-antipatterns
- Do not run `dry_run=false` before you check the `dry_run=true` diff. Imports create and update real entities.
- Do not assume full type coverage. Unmapped types appear in `types_skipped`, not in the graph.
- Do not use `icg.import-from-state` to delete entities. It only upserts. Entities absent from the source stay in the graph. Use `icg.test-drift` to detect them.
- Do not prefer `icg.discover` when a `tfstate` or CAI file exists. `icg.import-from-state` is cheaper and needs no live credentials.

## icg.discover
`icg.discover` (W3 of `EP-112`) finds live cloud resources and reconciles them into the ICG graph.
It reuses the same idempotent reconciler as `icg.import-from-state`.

For GCP, it lists resources with the `gcloud` CLI:
- Cloud Run
- Cloud SQL
- GCS buckets
- Service Accounts
- Pub/Sub topics

Use it when no structured artifact exists, or to catch resources created outside IaC.
It requires `gcloud` ADC credentials.

### Recommended CMDB workflow for GCP
1. **Bootstrap**: import from structured artifacts with `icg.import-from-state source=terraform|cai path=... env=... dry_run=true`. Review the diff, then run `dry_run=false`.
2. **Live discovery**: update from live cloud infrastructure with `icg.discover provider=gcp env=... dry_run=true`. Review the diff, then run `dry_run=false` (requires `gcloud` ADC).
   Both tools use deterministic `env:type:name` IDs, so repeat runs create no duplicates.
3. **Verify**: run `icg.test-drift` to compare the graph against GCP (`missing_in_gcp` and `undeclared_in_graph`). Run `icg.compliance-report` and `icg.gate-check` to evaluate policies and block deploys on violations. Set `icg.assess-schedule auto_discover=true` to automate periodic discovery and checks.
4. **Audit**: run `icg.entity-history` and `icg.edge-history` to see who changed each record and when (`actor` = A2A session).

Standard rule: run `icg.import-from-state` (cheap, offline) before `icg.discover` (live, needs credentials). Always run `dry_run=true` before you save changes.

## icg.discover-parameters
- `env` (string, required): target environment.
- `provider` (string, optional, default `"gcp"`): only `"gcp"` is valid today (`CD-1109` plans `aws`).
- `project` (string, optional): GCP project ID. When empty, the service reads `metadata.project_id` from a `type_id=project` entity in the graph.
- `types` (`[]string`, optional): filters kinds to discover (`cloud_run`, `cloud_sql`, `bucket`, `service_account`, `pubsub_topic`). Empty discovers all types.
- `dry_run` (bool, optional, default `false`): when `true`, returns the diff without saving.

The response uses the same shape as `icg.import-from-state` (`new`, `updated`, `unchanged`, `persisted`).

## icg.discover-example
Run a dry-run live discovery:
```text
icg.discover provider="gcp" project="my-proj" env="prod" types=["bucket","service_account"] dry_run=true
```
Example output:
```json
{
  "source": "gcp",
  "env": "prod",
  "parsed": 8,
  "new": [],
  "updated": [],
  "unchanged": 3,
  "persisted": false
}
```
Without `project` (resolved from the graph):
```text
icg.discover env="prod" dry_run=false
```

## icg.discover-errors
- Empty `env`: HTTP 400 `"env is required"`.
- Unsupported `provider` (for example, `azure`): HTTP 400 `"unsupported provider"`.
- Empty `project` that cannot resolve from the graph: HTTP 400 `"project is required"`.
- Missing GCP credentials: HTTP 400 (`"credentials not found"`; run `gcloud auth application-default login`).
- Database error: HTTP 500.

## icg.discover-antipatterns
- Do not choose `icg.discover` first when a `tfstate` or CAI file exists. `icg.import-from-state` is cheaper and more complete.
- Do not run live discovery in a tight loop. Each resource type runs a `gcloud` call and consumes quota and network time.
- Do not confuse `icg.discover` with `icg.test-drift`. `icg.discover` imports live resources into the graph. `icg.test-drift` only reports drift without importing.
- Do not run without `dry_run=true` first.
- Do not register entities manually with `icg.entity-register` when discovery covers that type. Manual records drift from real infrastructure and are not idempotent per source.
- Do not skip verification (`icg.test-drift` and compliance checks) after import. Structured files can be stale relative to the cloud.
- Do not treat the CMDB as a deploy tool. ICG describes and validates infrastructure. Terraform and `gcp-ops` run real deploys.
