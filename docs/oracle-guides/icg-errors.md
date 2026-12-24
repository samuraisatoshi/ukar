title: ICG errors reference - compliance, drift, gate, codegen errors
domain: errors
search_phrases:
  - icg error compliance drift gate codegen 422 404 500
  - infrastructure control graph error messages resolution
  - icg entity not found policy violation gate blocked

## icg-entity-not-found

This error occurs when `icg.entity-get`, `icg.entity-update`, `icg.edge-link`, or `icg.graph-view` receives an unknown `entityId` for the workspace.
The API returns HTTP `404` with `"entity not found: <entityId>"`.
Common causes include a typo in `entityId`, a wrong workspace, or a deleted entity with stale callers.

## icg-entity-not-found-resolution

Run `icg.entity-list workspaceId="<ws>"` to list all entities and verify `entityId`.
Confirm that `workspaceId` matches the workspace where you ran `icg.entity-register`.
If you deleted the entity on purpose, update edges that point to it with `icg.edge-link`.

## icg-entity-not-found-prevention

Check `entityId` with `icg.entity-get` before you run edge or graph-view calls.
Run `icg.test-graph` to detect dangling edges that point to missing entities.
Store `entityId` values in versioned configuration variables instead of hardcoded strings.

## icg-type-not-found

This error occurs when `icg.entity-register` or `icg.relation-register` receives an unregistered `entityType` or `relationType`.
The API returns HTTP `422` with `"entity type not found: <type>"` or `"relation type not found: <type>"`.
This means the graph type catalog is incomplete.

## icg-type-not-found-resolution

Run `icg.type-list` for entity types or `icg.relation-list` for relation types.
Register the missing type with `icg.type-register` or `icg.relation-register` before you retry.
Type names are case-sensitive. Fix any typo in the string.

## icg-type-not-found-prevention

Keep the type catalog in version control (for example, `scripts/icg/bootstrap-types.sh`).
Run that script during environment bootstrap.
Run `icg.type-list` at the start of ICG work to confirm the catalog is complete.

## icg-policy-violation

This result occurs when `icg.compliance-eval` detects an entity that violates an active policy.
It is not an HTTP error.
The API returns HTTP `200` with `violations: [{entityId, policyId, detail, severity}]`.
An entity attribute breaks the rule in a policy from `icg.policy-add`.

## icg-policy-violation-resolution

Read the `detail` field to identify the incorrect attribute.
Update the attribute with `icg.entity-update`.
Run `icg.compliance-eval` again to confirm the fix.
Block deployments for `severity=critical` violations until you fix them.

## icg-policy-violation-prevention

Run `icg.compliance-eval` before every deployment.
Use `icg.assess-schedule` for periodic automatic checks.
Add `icg.compliance-eval` as an infrastructure kanban card gate through `icg.gate-check`.

## icg-gate-blocked

This result occurs when `icg.gate-check` returns a gate with status `open` or `failed` for a kanban card.
The gate blocks workflow progress.
ICG creates gates automatically when `icg.compliance-eval` detects critical violations in the card workspace.
The API returns HTTP `200` with a gate status other than `"passed"`.

## icg-gate-blocked-resolution

Fix the violations listed by the gate with `icg.entity-update` and verify with `icg.compliance-eval`.
Run `icg.gate-check` again.
The gate moves to `"passed"` automatically when no critical violations remain.
Run `icg.gate-list status="open"` to see all pending gates in the workspace.

## icg-gate-blocked-prevention

Keep all ICG entity attributes correct before you start deployment cards.
Use `icg.test-policy` with baseline fixtures in CI to catch compliance regressions early.
Check `icg.gate-list status="open"` before you move cards to review.

## icg-codegen-template-error

This error occurs when `icg.codegen-compile` or `icg.template-render` cannot render a Go template for an entity.
A referenced attribute (for example, `{{.Attributes.region}}`) does not exist on the entity.
The API returns HTTP `422` with `"template execution error: <key> not found"`, or adds the entity to `skipped`.

## icg-codegen-template-error-resolution

Read entity attributes with `icg.entity-get`.
Add the missing attribute with `icg.entity-update`.
Run `icg.codegen-compile` again.
Or update the template with `icg.template-register` to set a default for optional attributes (for example, `{{or .Attributes.region "us-central1"}}`).

## icg-codegen-template-error-prevention

Define required attributes on the entity type with `icg.type-register` using the `attributes` field.
Check that all entities have required attributes with `icg.codegen-preview` before `icg.codegen-compile`.
Add `icg.test-generated` as a CI pipeline gate.

## icg-drift-detected

This result occurs when `icg.test-drift` detects a difference between the ICG graph and the real cloud resource.
It is not an HTTP error.
The API returns HTTP `200` with `drifted: true` and `drifts: [{entityId, field, expected, actual}]`.
Either the cloud resource changed outside ICG, or the graph needs an update after a change.

## icg-drift-detected-resolution

Decide per drift item:
- Option (a): Update the ICG graph with `icg.entity-update` to match the real cloud state. Use this option for intentional, undocumented changes.
- Option (b): Fix the cloud resource through Terraform apply or the console to match the ICG graph. Use this option for accidental or unauthorized changes.

## icg-drift-detected-prevention

Use `icg.codegen-compile` and `icg.deploy-script-gen` for all ICG-managed infrastructure changes.
This avoids manual cloud changes that leave the graph stale.
Run `icg.test-drift` on a schedule with `icg.assess-schedule` to detect accidental drift early.
