title: ICG lifecycle wizard - start here to use ICG as a CMDB (declare-first, step by step)
domain: workflows
search_phrases:
  - where to start to provision infrastructure with ICG in Ukar
  - correct sequence to create declare-first cloud resources
  - step by step ICG wizard declare apply verify CMDB
  - correct order plan declare dependencies status apply update cross-check
  - new agent how to use ICG infrastructure journey
  - how to create GCP cloud run bucket cloud sql pubsub in Ukar
  - how to provision cloud infrastructure step by step
  - create cloud resource first or register in ICG first

## icg-lifecycle-overview

Start here whenever you provision, change, or audit infrastructure with ICG.
Do not run steps from memory.
Call `icg.lifecycle-next` with `env`, optional `intent`, and drift counts from `icg.test-drift`.
The tool reads the real graph and returns the next step (`step`, `intent`, `description`, `tool`, `args`, `blocked`, `blockers`, `checklist`, `guide_ref`, `done`).
Run that step, check the checklist, and call `icg.lifecycle-next` again.
This guide holds the reference text for `guide_ref`.

Golden rule: the ICG graph is the source of intent.
Declare every resource in the graph before you create it in the cloud.
Derive real infrastructure from the graph (codegen to Terraform or `gcp-ops`).
Never create a real resource first and register it later.
That order skips policy gates, drops dependency order, and causes drift.

Run one step at a time as a wizard.
After each step, report what you did and any key reminders.
Ask the user for confirmation before you move on.
Always start with `icg.lifecycle-next` or `icg-lifecycle-step-0-rota`.

## icg-lifecycle-step-0-rota

Step 0 - Choose the route.
Ask whether the resources already exist in the cloud.
- No (greenfield, new resources): Use the declare-first route. Run `step-1` through `step-7` in order.
- Yes (brownfield, legacy infrastructure, or audit): Use the discovery route. Follow guide `icg-discovery` (`icg.import-from-state` or `icg.discover`), then jump to `step-7`.

Confirm the route with the user before you continue.
The rest of this guide covers the declare-first route.

## icg-lifecycle-step-1-planejar

Step 1 - Plan.
Define scope, environment (`dev`, `staging`, or `prod`), goal, and constraints.
List each planned resource and its ICG type (for example, `bucket`, `service_account`, `network`, `subnet`, `secret`, `cloud_run`, `cloud_sql`, `pubsub_topic`).
Most ICG tools require `env` to scope the graph to one environment.
Do not create cloud resources or register entities yet.
Confirm with the user that the list of resources, types, and `env` is correct before `step-2`.

## icg-lifecycle-step-2-declarar

Step 2 - Declare resources with logical IDs.
Register any missing entity type with `icg.type-register`.
Declare each resource with `icg.entity-register`.
Use the deterministic ID pattern `env:type:name` (for example, `id="prod:cloud_run:api"`, `type_id="cloud_run"`, `env="prod"`, `name="api"`).
Add metadata such as `region` and `project_id`.
Declare every entity before you create the cloud resource.
Use the same `env:type:name` pattern as discovery to keep future syncs idempotent.
A `type_id=project` entity with `metadata.project_id` helps `icg.discover` resolve the project later.
Confirm that `icg.entity-list env=<env>` shows every planned entity before `step-3`.

## icg-lifecycle-step-3-dependencias

Step 3 - Model dependencies.
Register any missing relation type with `icg.relation-register`.
Link resources with `icg.edge-link` (for example, `cloud_run` `depends_on` `cloud_sql`, or `service_account` `grants` `secret`).
Edges set the topological apply order so dependencies deploy first.
`icg.deploy-script-gen` follows that edge order.
The server rejects edges between incompatible types.
Confirm that `icg.graph-view env=<env>` shows all dependencies and zero cycles before `step-4`.

## icg-lifecycle-step-4-status

Step 4 - Check pending items and gate status.
Run `icg.compliance-report env=<env>` and `icg.gate-check env=<env>` before you apply changes.
Use `icg.graph-view` to inspect the declared inventory.
Resources that do not exist in the cloud appear later in `icg.test-drift` as `declared-not-in-gcp`.
If the gate is `CLOSED` due to a violation, fix entities or policies in the graph first.
Never apply changes while the gate is closed.
Confirm that compliance has no blocking violations and the gate is `OPEN` before `step-5`.

## icg-lifecycle-step-5-aplicar

Step 5 - Apply changes in the cloud.
Generate artifacts from the graph with `icg.codegen-compile env=<env>`.
Use `icg.plan` for a dry run and `icg.deploy-script-gen` for a script in topological order.
Apply changes with Terraform or `gcp-ops` (see guides `terraform-ops` and `gcp-ops`).
Always derive the apply from the graph.
Never write ad-hoc apply commands outside the graph.
Follow edge order so dependencies apply first.
Confirm environment and blast radius with the user before applying.
Confirm that apply succeeds and the cloud resources exist before `step-6`.

## icg-lifecycle-step-6-atualizar

Step 6 - Update the graph with post-apply data.
Run `icg.entity-update` to record fields that exist only after apply (`self_link`, generated IDs, IPs).
Or run `icg.discover dry_run=true` to compare declared and live state.
Fix any mismatch now so it does not become permanent drift.
Every mutation writes an audit event with your session as `actor`.
Confirm that the graph matches real post-apply state before `step-7`.

## icg-lifecycle-step-7-crosscheck

Step 7 - Cross-check graph and cloud.
Run `icg.test-drift env=<env>` to compare the declared graph against live GCP state.
`missing_in_gcp` means a declared resource is missing in the cloud (incomplete apply).
`undeclared_in_graph` means a cloud resource exists outside the graph (untracked change).
Run `icg.compliance-report` and `icg.gate-check` again against live state.
Import any `undeclared_in_graph` resource through discovery.
Clear every drift item before you finish.
Confirm zero drift violations and an `OPEN` gate before the audit step.

## icg-lifecycle-auditoria

Audit and closeout.
Produce a summary with three items:
- Inventory: Run `icg.graph-view env=<env>` and `icg.entity-list env=<env>` for declared entities and edges.
- Compliance: Report `icg.test-drift` (zero drift) and `icg.gate-check` (`OPEN`).
- Trail: Run `icg.entity-history` and `icg.edge-history` for touched resources (who, when, what).

Present what you declared, what you applied, and which drift items you fixed.
State readiness for the next environment (`dev` to `staging` to `prod`) or next resource batch.
The workflow ends only with zero drift and an open gate.
Record any open item as an explicit next step.
Ask the user to approve the inventory and readiness before you close.

## icg-lifecycle-antipatterns

- Do not create a cloud resource before you declare it in the graph.
- Do not skip `step-4` (compliance and gate) and apply directly. The gate blocks non-compliant applies.
- Do not register entities with ad-hoc IDs. Use `env:type:name` to stay idempotent with discovery.
- Do not mark the workflow done without `step-7` (`icg.test-drift`). Without it, you cannot confirm graph-cloud match.
- Do not advance without confirming the previous checkpoint. Gates between steps give the wizard its value.
- Do not force declare-first on existing infrastructure. Use `icg-discovery` and jump to `step-7`.
