title: "ICG W5 - test suite tools (graph, generated, drift, policy, fixtures)"
domain: tools
search_phrases:
  - "icg test graph generated drift policy fixture regression"
  - "infrastructure control graph validation testing terraform"
  - "icg.test-graph icg.test-drift icg.fixture-save"

## icg.test-graph

`icg.test-graph` checks the structural integrity of an ICG graph for one workspace. It detects invalid `entityType` references, dangling edges, dependency cycles, and isolated components. It requires `workspaceId` (string). It returns `{passed: bool, issues: [{type, entityId, detail}]}`. Run it before any codegen or compliance step.

## icg.test-graph-parameters

- `workspaceId` (string, required).
- No other parameters apply. The tool checks the full workspace graph.

## icg.test-graph-example

`icg.test-graph workspaceId="acme-api"` returns `{passed: false, issues: [{type: "dangling_edge", entityId: "old-api-prod", detail: "edge points to deleted entity 'legacy-db'"}, {type: "invalid_type", entityId: "orphan-svc", detail: "entityType 'unknown-type' not in registry"}]}`.

## icg.test-graph-errors

- Missing `workspaceId`: returns HTTP 404.
- Database unreachable: returns HTTP 500.
- Empty graph: returns HTTP 200 with `passed: true` and `issues: []`.

## icg.test-graph-antipatterns

Do not ignore `"dangling_edge"` issues. Dangling edges produce Terraform artifacts with broken references. Do not use `icg.test-graph` as the only quality gate. Pair it with `icg.test-generated` and `icg.compliance-eval`.

## icg.test-generated

`icg.test-generated` runs `terraform validate` and `tflint` on compiled ICG artifacts. It requires `workspaceId` (string). Optional `entityType` (string) limits scope. Optional `artifactDir` defaults to `docs/icg-artifacts/<workspaceId>/`. It returns `{passed: bool, results: [{entityId, artifact, valid, errors: []}]}`. `terraform` and `tflint` must be in `PATH`.

## icg.test-generated-parameters

- `workspaceId` (string, required).
- `entityType` (string, optional).
- `artifactDir` (string, optional): directory matching `outputDir` from `icg.codegen-compile`.
- Runs `terraform validate` and `tflint` on each file.

## icg.test-generated-example

`icg.test-generated workspaceId="acme-api"` returns `{passed: true, results: [{entityId: "api-prod", artifact: "api-prod.tf", valid: true, errors: []}]}`. On error, `errors` contains messages such as `["Error: Invalid provider configuration at line 3"]`.

## icg.test-generated-errors

- Missing `workspaceId`: returns HTTP 404.
- No artifacts in `artifactDir`: returns HTTP 422 `"no compiled artifacts found"`.
- Missing `terraform`: returns HTTP 500 `"terraform not found in PATH"`.
- Database error: returns HTTP 500.

## icg.test-generated-antipatterns

Run `icg.codegen-compile` before `icg.test-generated`. Stale artifacts cause false results. Do not confuse `terraform validate` syntax errors with runtime provider errors. `validate` does not connect to the cloud provider.

## icg.test-drift

`icg.test-drift` compares ICG graph state against real cloud resources (GCP by default). It requires `workspaceId` and `entityType` (strings). Optional `provider` (`gcp|aws|azure`, default `gcp`) selects the cloud. It returns `{drifted: bool, drifts: [{entityId, field, expected, actual}]}`. It performs read-only `gcloud`/API checks.

## icg.test-drift-parameters

- `workspaceId` (string, required).
- `entityType` (string, required).
- `provider` (string, optional): default `"gcp"`.
- Requires cloud credentials in the environment (for GCP, `GOOGLE_APPLICATION_CREDENTIALS`).

## icg.test-drift-example

`icg.test-drift workspaceId="acme-api" entityType="cloudrun-service"` returns `{drifted: true, drifts: [{entityId: "api-prod", field: "attributes.region", expected: "us-central1", actual: "us-east1"}]}`.

## icg.test-drift-errors

- Missing `workspaceId`: returns HTTP 404.
- Invalid `entityType`: returns HTTP 422.
- Missing cloud credentials: returns HTTP 500 `"cloud credentials not configured"`.
- Missing cloud resource: returns drift type `"missing_in_cloud"`.
- Database error: returns HTTP 500.

## icg.test-drift-antipatterns

Do not run `icg.test-drift` in tight automated loops. Every call queries cloud APIs with latency and quota cost. Use `icg.assess-schedule` for periodic checks. Do not confuse ICG-to-cloud drift with code-to-cloud drift (`terraform plan`).

## icg.test-policy

`icg.test-policy` evaluates ICG compliance policies against saved static fixtures without querying production data. It requires `fixtureId` (string). Optional `policyIds` (`[]string`) limits checked policies. It returns `{passed: bool, violations: [{entityId, policyId, detail, severity}]}`. Use it for CI policy regression tests.

## icg.test-policy-parameters

- `fixtureId` (string, required): fixture saved via `icg.fixture-save`.
- `policyIds` (`[]string`, optional): empty tests all active policies.
- Read-only. Causes no side effects.

## icg.test-policy-example

`icg.test-policy fixtureId="acme-api-baseline-2026q2" policyIds=["require-ssl","no-public-bucket"]` returns `{passed: false, violations: [{entityId: "old-bucket", policyId: "no-public-bucket", detail: "bucket is public", severity: "critical"}]}`.

## icg.test-policy-errors

- Missing `fixtureId`: returns HTTP 404 `"fixture not found"`.
- Missing `policyId`: returns HTTP 422 `"policy not found: <id>"`.
- Database error: returns HTTP 500.

## icg.test-policy-antipatterns

Do not replace production `icg.compliance-eval` with `icg.test-policy`. Fixtures are static snapshots that can become stale. Use `icg.test-policy` only for CI regression tests that need stable graph input.

## icg.fixture-save

`icg.fixture-save` saves a snapshot of the current workspace ICG graph as a named regression fixture. It requires `workspaceId` and `fixtureId` (strings). Optional `description` (string) explains the snapshot. It returns `{fixtureId, workspaceId, entity_count, edge_count, saved_at}`. Fixtures are immutable after creation.

## icg.fixture-save-parameters

- `workspaceId` (string, required).
- `fixtureId` (string, required): unique name (such as `"baseline-2026q2"` or `"pre-migration"`).
- `description` (string, optional).
- Duplicate `fixtureId` returns HTTP 409 `"fixture already exists"`.

## icg.fixture-save-example

`icg.fixture-save workspaceId="acme-api" fixtureId="baseline-2026q2" description="Graph state before Cloud Run v2 migration"` returns `{fixtureId: "baseline-2026q2", workspaceId: "acme-api", entity_count: 12, edge_count: 18, saved_at: "2026-07-11T..."}`.

## icg.fixture-save-errors

- Missing `workspaceId`: returns HTTP 404.
- Empty `fixtureId`: returns HTTP 400.
- Duplicate `fixtureId`: returns HTTP 409.
- Empty graph: saves fixture with `entity_count: 0` (not an error).
- Database error: returns HTTP 500.

## icg.fixture-save-antipatterns

Do not use generic names like `"test"` or `"backup"`. Include date and context in `fixtureId`. Do not try to overwrite existing fixtures. Create a new `fixtureId` for each snapshot. Graph changes do not update saved fixtures.

## icg.fixture-list

`icg.fixture-list` returns all fixtures saved for a workspace. It requires `workspaceId` (string). It returns an array of `{fixtureId, description, entity_count, edge_count, saved_at}`. Use it to discover fixtures before `icg.test-policy` or for snapshot audits.

## icg.fixture-list-parameters

- `workspaceId` (string, required).
- No other filters apply. Results sort by `saved_at` descending (newest first).

## icg.fixture-list-example

`icg.fixture-list workspaceId="acme-api"` returns `[{fixtureId: "baseline-2026q2", entity_count: 12, edge_count: 18, saved_at: "2026-07-11T..."}, {fixtureId: "pre-migration-q1", ...}]`.

## icg.fixture-list-errors

- Missing `workspaceId`: returns HTTP 404.
- No fixtures: returns HTTP 200 with an empty array.
- Database error: returns HTTP 500.

## icg.fixture-list-antipatterns

Do not use `icg.fixture-list` to count current graph entities. `entity_count` reflects the save date, not current state. Call `icg.entity-list` for current counts.
