title: "ICG W2 - policy and compliance tools"
domain: tools
search_phrases:
  - "icg policy compliance evaluation report"
  - "infrastructure control graph rules governance"
  - "icg.policy-add icg.compliance-eval icg.gate-check"

## icg.policy-add

`icg.policy-add` registers a compliance policy in ICG. It requires `policyId` (string), `rule` (CEL or free-text expression), `entityType` (string), `severity` (`critical|high|medium|low`), and `workspaceId` (string). Optional `description` (string) explains the rule. It returns the registered `Policy`. Use it to define infrastructure invariants before `icg.compliance-eval`.

## icg.policy-add-parameters

- `policyId` (string, required): unique identifier (such as `"require-ssl-termination"` or `"no-public-bucket"`).
- `rule` (string, required): rule expression.
- `entityType` (string, required): target entity type for the policy.
- `severity` (string, required): `critical`, `high`, `medium`, or `low`.
- `workspaceId` (string, required).
- `description` (string, optional).

## icg.policy-add-example

`icg.policy-add policyId="require-ssl" rule="entity.attributes.ssl == 'true'" entityType="cloudrun-service" severity="critical" workspaceId="acme-api" description="All Cloud Run services must have SSL enabled"` returns `{id, policyId, rule, entityType, severity, workspaceId, active: true, created_at}`.

## icg.policy-add-errors

- Empty `policyId`: returns HTTP 400 `"policyId is required"`.
- Duplicate `policyId`: returns HTTP 409 `"policy already exists"`.
- Invalid `severity`: returns HTTP 422 `"severity must be one of: critical, high, medium, low"`.
- Missing `entityType`: returns HTTP 422.
- Database error: returns HTTP 500.

## icg.policy-add-antipatterns

Do not use generic `policyId` names like `"policy-1"`. Use descriptive invariant names. Do not write rules without a specific `entityType`. Unscoped global policies are hard to audit. Do not register the same rule under multiple policy names.

## icg.policy-list

`icg.policy-list` returns registered compliance policies. Optional filters are `workspaceId` (string), `entityType` (string), `severity` (string), and `active` (bool, default `true`). It returns an array of `Policy`. Call it before `icg.compliance-eval` to check which policies are active.

## icg.policy-list-parameters

- `workspaceId` (string, optional).
- `entityType` (string, optional).
- `severity` (string, optional): `critical|high|medium|low`.
- `active` (bool, optional): default `true`. Pass `false` to list deactivated policies.
- Combined filters use AND logic.

## icg.policy-list-example

`icg.policy-list workspaceId="acme-api" severity="critical"` returns all critical policies in workspace `acme-api`. `icg.policy-list active=false` lists deactivated policies for audit history.

## icg.policy-list-errors

- Invalid `severity`: returns HTTP 422.
- Database error: returns HTTP 500.
- Empty result: returns HTTP 200 with an empty array, not HTTP 404.

## icg.policy-list-antipatterns

Do not call `icg.policy-list` repeatedly at runtime. Cache the policy catalog per session. Do not treat `icg.policy-list` as a substitute for `icg.compliance-eval`. Listing policies does not evaluate compliance.

## icg.policy-deactivate

`icg.policy-deactivate` disables a policy without deleting it, keeping evaluation history. It requires `policyId` (string) and `workspaceId` (string). It sets `active=false` and returns the updated `Policy`. Deactivated policies do not run during later `icg.compliance-eval` calls. Check state with `icg.policy-list`. Re-adding the same `policyId` with `icg.policy-add` returns HTTP 409.

## icg.policy-deactivate-parameters

- `policyId` (string, required).
- `workspaceId` (string, required).
- No other parameters apply. To change a rule, deactivate it and register a new `policyId`.

## icg.policy-deactivate-example

`icg.policy-deactivate policyId="require-ssl" workspaceId="acme-api"` returns `{policyId, active: false, deactivated_at}`. The policy stays in the database, but future evaluations skip it.

## icg.policy-deactivate-errors

- Missing `policyId`: returns HTTP 404 `"policy not found"`.
- Already inactive policy: returns HTTP 200 (idempotent).
- Empty `workspaceId`: returns HTTP 400.

## icg.policy-deactivate-antipatterns

Do not delete policies directly in the database to bypass this endpoint. Do not deactivate critical policies without kanban CD approval. Create a side-task first. Do not deactivate policies to pause checks during deploys without a reactivation plan.

## icg.compliance-eval

`icg.compliance-eval` checks all workspace entities against active policies. It requires `workspaceId` (string). Optional `entityType` (string) scopes to one entity type. Optional `policyId` (string) checks one policy. It returns `{compliant: bool, violations: [{entityId, policyId, detail, severity}], evaluated_at}`. Call it before deploy gates.

## icg.compliance-eval-parameters

- `workspaceId` (string, required).
- `entityType` (string, optional): limits evaluation to one `EntityType`.
- `policyId` (string, optional): evaluates only this policy.
- Without filters, it evaluates all entities against all active policies in the workspace.

## icg.compliance-eval-example

`icg.compliance-eval workspaceId="acme-api"` returns `{compliant: false, violations: [{entityId: "api-prod", policyId: "require-ssl", detail: "ssl attribute missing", severity: "critical"}], evaluated_at: "..."}`. Use `violations[*].severity` to order fixes.

## icg.compliance-eval-errors

- Missing `workspaceId`: returns HTTP 404.
- No active policies: returns HTTP 200 with `compliant: true` and `violations: []`.
- Missing `entityType`: returns HTTP 422.
- Database error: returns HTTP 500.

## icg.compliance-eval-antipatterns

Do not replace infrastructure tests with `icg.compliance-eval`. It checks only attributes stored in the ICG graph, not real GCP state. Run `icg.test-drift` to detect real-state drift. Do not ignore `severity=medium` violations. Many medium issues together widen the attack surface.

## icg.compliance-report

`icg.compliance-report` builds a historical compliance report from prior evaluations. It requires `workspaceId` (string). Optional `desde` and `ate` (ISO8601 strings) set the time window. Optional `format` (`json|summary`, default `json`) sets output format. It returns `{workspace_id, period, total_evaluations, pass_rate, violations_by_severity, trend}`. Use it for governance reports.

## icg.compliance-report-parameters

- `workspaceId` (string, required).
- `desde` (string, ISO8601, optional): window start.
- `ate` (string, ISO8601, optional): window end (default: now).
- `format` (string, optional): `"json"` returns the full object. `"summary"` returns compact text for logs.

## icg.compliance-report-example

`icg.compliance-report workspaceId="acme-api" desde="2026-06-01T00:00:00Z"` returns `{workspace_id: "acme-api", period: {from, to}, total_evaluations: 12, pass_rate: 0.75, violations_by_severity: {critical: 3, high: 1}, trend: "improving"}`.

## icg.compliance-report-errors

- Missing `workspaceId`: returns HTTP 404.
- Invalid `desde` or `ate` format: returns HTTP 422.
- No evaluations in window: returns HTTP 200 with `total_evaluations: 0`.
- Database error: returns HTTP 500.

## icg.compliance-report-antipatterns

Do not confuse `icg.compliance-report` (aggregated history) with `icg.compliance-eval` (single check). Do not use windows shorter than one week for `trend` values, because short windows are noisy. Always pass `desde` and `ate` in environments with long histories to limit response size.
