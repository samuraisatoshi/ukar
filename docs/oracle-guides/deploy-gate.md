---
title: "deploy-gate - deploy gates, preflight, reconcile, and infrastructure validation"
domain: tools
tags: [deploy, gate, preflight, reconcile, infra, validate, log, ukar-infra]
related_tools: [deploy_gate-open, deploy_gate-pass, deploy_gate-fail, deploy_gate-skip, deploy_gate-list, deploy_gate-blocking, deploy_preflight, deploy_reconcile, deploy_infra-verify, deploy_graph-validate, deploy_migrate-scan, deploy_log-list, deploy_log-parse, deploy_log-assess]
search_phrases:
  - how to open pass or fail a deploy gate in Ukar
  - how to check which gates block a deploy pipeline
  - how to run preflight before applying a deploy
  - how to reconcile infrastructure with desired state in Ukar
  - how to inspect and analyze deploy logs in Ukar
  - how to validate a dependency graph and scan deploy migrations
  - what will-create means in a greenfield deploy preflight
  - which real cloud checks deploy preflight runs against the GCP project
  - how the preflight result becomes a mandatory pipeline gate
---

## deploy-gate

Gates are checkpoints that a deploy pipeline must pass before it proceeds.
- `deploy_gate-open` registers a gate on a pipeline.
- `deploy_gate-pass` approves a gate.
- `deploy_gate-fail` blocks a gate with a required `reason`.
- `deploy_gate-skip` skips a gate with an audited `justification`.
- `deploy_gate-list` returns all gates and statuses for a pipeline.
- `deploy_gate-blocking` returns only blocking gates.

Preflight and reconcile tools check deploy readiness and drift:
- `deploy_preflight` runs pre-deploy checks without resource changes. It returns `{checks: [{name, status, message}]}`.
- `deploy_reconcile` compares the manifest with live GCP or Azure state and reports drift. It applies changes only when `apply=true`.

Infrastructure and log tools validate health and diagnose failures:
- `deploy_infra-verify` checks whether infrastructure resources exist and report healthy status.
- `deploy_graph-validate` validates the deploy dependency graph and finds cycles.
- `deploy_migrate-scan` detects pending migrations before deploy.
- `deploy_log-list` lists pipeline execution logs.
- `deploy_log-parse` extracts structured events, errors, warnings, and steps.
- `deploy_log-assess` uses an LLM to diagnose root cause from logs.

### Preflight checks and will-create semantics
`deploy_preflight` runs 9 data checks:
- `manifest-validation`
- `manifest-parity`
- `config-value-source`
- `contract-required-env`
- `secret-source-declared`
- `shared-resource-missing`
- `intrinsic-param-conflict`
- `shared-resource-evolution`
- `contract-evolution-gate`

It also runs 5 live cloud checks on the GCP project from `workspace.cloud-project-add`:
- `cloud-apis`: checks enabled APIs.
- `cloud-secrets`: checks if referenced secret names exist in Secret Manager.
- `cloud-service-account`: checks if the runtime service account exists.
- `cloud-image`: checks if the image exists in Artifact Registry.
- `cloud-drift`: runs a read-only manifest audit against live state (informational).

Missing resources that the runbook creates (APIs and service accounts) return `status:"will-create"`. These items appear in output and never block deploy.
Missing resources that the runbook does not create return `status:"fail"` and block deploy. Examples include images, secret values, and unregistered projects.
Missing or expired gcloud credentials return `status:"fail"`. The `detail` field contains the exact command `gcloud auth login`.

Global `ok` is true when no check returns `fail`. `deploy_preflight` never changes cloud state. Drift uses the reverse-engineer audit, not the reconciler.

When you pass `pipeline_id`, `deploy_preflight` writes the result to the canonical `preflight` gate. `ok=true` sets `passed`.
`ok=false` sets `failed` and blocks promotion with `ErrGateBlocked`. Clear the block with a passing rerun or an audited `deploy_gate-skip`.
The compiled deployment runbook (W1) calls `deploy.preflight` at step 0 and stops when `ok=false`.

## deploy-gate-parameters

- `deploy_gate-open`, `deploy_gate-pass`, `deploy_gate-fail`, `deploy_gate-skip`: require `pipeline_id` and `gate`. `deploy_gate-fail` also requires `reason`. `deploy_gate-skip` also requires `justification`.
- `deploy_gate-list`, `deploy_gate-blocking`: require `pipeline_id`.
- `deploy_preflight`: requires `workspaceId`, `service`, and `env`. Optional `pipeline_id` records the canonical gate.
- `deploy_reconcile`: requires `workspaceId`, `service`, and `env`. Optional `apply` boolean defaults to `false` (report drift only).
- `deploy_infra-verify`, `deploy_migrate-scan`: require `workspaceId` and `service`.
- `deploy_graph-validate`: requires `workspaceId`.
- `deploy_log-list`, `deploy_log-parse`, `deploy_log-assess`: require `pipeline_id`. `deploy_log-list` accepts optional `limit`.

## deploy-gate-example

```
# List all gates for a pipeline
deploy_gate-list pipeline_id="pipe-abc123"
# Returns: [{gate:"security-scan", status:"passed"}, {gate:"qa-approval", status:"blocking"}, ...]

# List only blocking gates
deploy_gate-blocking pipeline_id="pipe-abc123"

# Approve a gate manually
deploy_gate-pass pipeline_id="pipe-abc123" gate="qa-approval"

# Fail a gate with a reason
deploy_gate-fail pipeline_id="pipe-abc123" gate="security-scan" reason="CVE-2026-xxxx found in image"

# Skip a gate with an audited justification
deploy_gate-skip pipeline_id="pipe-abc123" gate="load-test" justification="emergency hotfix approved by CTO"

# Run preflight before deploy
deploy_preflight workspaceId="UKAR" service="ukar-core" env="staging"
# Returns: {checks: [{name:"secrets-exist", status:"ok"}, {name:"quota-available", status:"warning", message:"80% quota used"}]}

# Reconcile infrastructure (dry run)
deploy_reconcile workspaceId="UKAR" service="ukar-core" env="staging"
# Returns: {drift: [{resource:"cloud-run-service", expected:"1Gi", actual:"512Mi"}]}

# Diagnose a failure with LLM log analysis
deploy_log-assess pipeline_id="pipe-abc123"
# Returns: {root_cause: "OOMKilled: container exceeded 512Mi memory limit", suggestion: "increase memory to 1Gi in manifest workload"}
```

## deploy-gate-errors

- `deploy_gate-pass` on a passed gate returns 422 `"gate already passed"`.
- `deploy_gate-fail` without `reason` returns 400.
- `deploy_gate-skip` without `justification` returns 400.
- `deploy_preflight` with missing credentials returns a check with `status:"fail"`, not an HTTP error.
- `deploy_reconcile apply=true` without cloud permissions returns 403.
- `deploy_log-assess` on a pipeline without logs returns 404 `"no logs available"`.
- `deploy_graph-validate` with a cycle returns `{valid: false, cycles: [...]}` with HTTP 200.

### Blocking data checks inside deploy_preflight
- `contract-required-env`: fails when a required service env var is missing from the manifest. It names the contract and missing keys.
- `secret-source-declared` (CD-DEPLOY-PASS-SECRETS-VAULT): fails when a secret lacks `secret-source.<name>` in the registry. It prints the declaration command. Paths outside the allowed charset also fail. Without a catalog, it returns `skip`.
- `shared-resource-missing` (CD-SHARED-RESOURCE-REGISTRY): fails at service scope when a shared ICG entity (2+ services) is missing from the project. It points to the orchestrator infra runbook. It returns `will-create` for the owner, and `skip` without discovery evidence.
- `intrinsic-param-conflict`: fails when two consumers disagree on an intrinsic parameter. It names both services, the parameter, and both values. Secret keys never enter this comparison.
- `shared-resource-evolution`: returns `warn` when the live resource parameter differs from active consumer declarations. It does not fail the deploy.

When data is not enough to evaluate any of these five checks, the check returns `skip`, never `ok`. Returning `ok` without data causes false green results.

## deploy-gate-antipatterns

- Do not call `deploy_gate-skip` without a real `justification`. Skipped gates create compliance findings during audit.
- Do not call `deploy_reconcile apply=true` before you review the dry run. Reconcile can delete unexpected resources.
- Do not ignore `status:"warning"` checks in preflight. High quota usage today becomes a hard failure tomorrow.
- Do not use `deploy_log-assess` as the only root-cause check in production incidents. Use it as a first pass to guide human review.
