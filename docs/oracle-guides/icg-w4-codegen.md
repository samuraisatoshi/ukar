title: "ICG W4 - codegen tools (template, compile, preview, plan, deploy-script)"
domain: tools
search_phrases:
  - "icg template codegen compile preview plan terraform"
  - "infrastructure control graph code generation terraform templates"
  - "icg.template-register icg.codegen-compile icg.plan icg.deploy-script-gen"

## icg.template-register

`icg.template-register` registers a code generation template in ICG. It requires `templateId` (string), `entityType` (string), `content` (Go template text with `{{.Attribute}}`), and `format` (`terraform|shell|yaml`). Optional `description` (string) documents the template. It returns the `Template` with `id`. Re-registering the same `templateId` replaces its content.

## icg.template-register-parameters

- `templateId` (string, required): unique ID (such as `"cloudrun-service-v1"` or `"pubsub-topic-iam"`).
- `entityType` (string, required): target `EntityType`.
- `content` (string, required): Go template using entity attribute variables.
- `format` (string, required): `"terraform"`, `"shell"`, or `"yaml"`.
- `description` (string, optional).

## icg.template-register-example

`icg.template-register templateId="cloudrun-v1" entityType="cloudrun-service" format="terraform" content='resource "google_cloud_run_service" "{{.EntityId}}" { name = "{{.EntityId}}" location = "{{.Attributes.region}}" }'` returns `{id, templateId, entityType, format, created_at}`.

## icg.template-register-errors

- Empty `templateId`: returns HTTP 400.
- Missing `entityType`: returns HTTP 422 `"entity type not found"`.
- Invalid Go template syntax: returns HTTP 422 `"invalid template: <error>"`.
- Invalid `format`: returns HTTP 422.
- Database error: returns HTTP 500.

## icg.template-register-antipatterns

Do not hard-code project IDs or regions in templates. Use `{{.Attributes.project}}` and `{{.Attributes.region}}`. Add versions to `templateId` names (such as `"cloudrun-v1"`, not `"cloudrun"`) when multiple versions exist. Test templates via `icg.codegen-preview` before you commit them.

## icg.template-render

`icg.template-render` renders one ICG template for one entity without saving to disk. It requires `templateId`, `entityId`, and `workspaceId` (all strings). It returns `{templateId, entityId, rendered: "<generated content>"}`. Unlike `icg.codegen-preview`, it tests only one template.

## icg.template-render-parameters

- `templateId` (string, required).
- `entityId` (string, required): entity whose attributes fill the template.
- `workspaceId` (string, required).
- The tool writes nothing to disk. It returns only the rendered text.

## icg.template-render-example

`icg.template-render templateId="cloudrun-v1" entityId="acme-api-api-prod" workspaceId="acme-api"` returns `{rendered: 'resource "google_cloud_run_service" "acme-api-api-prod" { name = "acme-api-api-prod" location = "us-central1" }'}`.

## icg.template-render-errors

- Missing `templateId`: returns HTTP 404.
- Missing `entityId`: returns HTTP 404.
- Missing template attribute: returns HTTP 422 `"template execution error: <key> not found"`.
- Empty `workspaceId`: returns HTTP 400.

## icg.template-render-antipatterns

Do not use `icg.template-render` to generate production artifacts. Use `icg.codegen-compile`, which validates and writes files. Use `icg.template-render` only to debug and preview new templates.

## icg.template-list

`icg.template-list` returns all templates registered in ICG. Optional filters are `entityType` (string) and `format` (string). It returns an array of `Template` with `id`, `templateId`, `entityType`, `format`, `description`, and `created_at`. Use it to inspect available templates before `icg.codegen-compile`.

## icg.template-list-parameters

- `entityType` (string, optional): filters templates for this `EntityType`.
- `format` (string, optional): `terraform|shell|yaml`.
- Combined filters use AND logic. Results sort by `templateId` ascending.

## icg.template-list-example

`icg.template-list entityType="cloudrun-service" format="terraform"` returns all Terraform templates for Cloud Run. `icg.template-list` with no filters returns the full catalog.

## icg.template-list-errors

- Invalid `format`: returns HTTP 422.
- Missing `entityType`: returns HTTP 200 with an empty array.
- Database error: returns HTTP 500.

## icg.template-list-antipatterns

Do not call `icg.template-list` to check one `templateId`. `icg.template-render` returns HTTP 404 directly. Do not confuse `icg.template-list` (code templates) with `icg.entity-list` (graph entities).

## icg.codegen-compile

`icg.codegen-compile` generates and writes code artifacts for all entities of one `entityType`. It requires `workspaceId` and `entityType` (strings). Optional `templateIds` (`[]string`) limits templates. Optional `outputDir` defaults to `docs/icg-artifacts/<workspaceId>/`. It returns `{compiled_files: [{path, entityId, templateId}], skipped: [{entityId, reason}]}`.

## icg.codegen-compile-parameters

- `workspaceId` (string, required).
- `entityType` (string, required).
- `templateIds` (`[]string`, optional): empty uses all active templates for `entityType`.
- `outputDir` (string, optional): default `docs/icg-artifacts/<workspaceId>/`. Overwrites existing files.

## icg.codegen-compile-example

`icg.codegen-compile workspaceId="acme-api" entityType="cloudrun-service"` writes a `.tf` file for each Cloud Run service in `acme-api`. It returns `{compiled_files: [{path: "docs/icg-artifacts/acme-api/acme-api-api-prod.tf", entityId: "acme-api-api-prod", templateId: "cloudrun-v1"}], skipped: []}`.

## icg.codegen-compile-errors

- Missing `workspaceId`: returns HTTP 404.
- Missing `entityType`: returns HTTP 422.
- No template for `entityType`: returns HTTP 422 `"no templates found for entityType"`.
- Missing entity attribute: the tool adds the entity to `skipped` and continues.
- Database error: returns HTTP 500.

## icg.codegen-compile-antipatterns

Do not run `icg.codegen-compile` in production before running `icg.codegen-preview` and reviewing the diff. Ensure every entity has all required attributes. Partial entities move to `skipped` and leave incomplete output silently.

## icg.codegen-preview

`icg.codegen-preview` previews code artifacts without writing to disk. It requires `workspaceId` and `entityType` (strings). Optional `entityIds` (`[]string`) limits preview to specific entities. It returns `{previews: [{entityId, templateId, content}]}`. Run it before `icg.codegen-compile` to check output with no side effects.

## icg.codegen-preview-parameters

- `workspaceId` (string, required).
- `entityType` (string, required).
- `entityIds` (`[]string`, optional): empty previews all entities of `entityType`.
- Writes nothing to disk.

## icg.codegen-preview-example

`icg.codegen-preview workspaceId="acme-api" entityType="cloudrun-service" entityIds=["acme-api-api-prod"]` returns `{previews: [{entityId: "acme-api-api-prod", templateId: "cloudrun-v1", content: "resource ...\n"}]}`.

## icg.codegen-preview-errors

- Missing `workspaceId`: returns HTTP 404.
- Missing `entityType`: returns HTTP 422.
- Missing `entityId`: returns HTTP 422 `"entity not found: <id>"`.
- Missing template attribute: preview puts the error inline inside `content`.
- Database error: returns HTTP 500.

## icg.codegen-preview-antipatterns

Do not use `icg.codegen-preview` to debug one template. `icg.template-render` is faster for one template-entity pair. Do not ignore inline errors in preview output before running `icg.codegen-compile`.

## icg.plan

`icg.plan` builds an ICG execution plan showing artifacts to create, update, or delete. It requires `workspaceId` and `entityType` (strings). Optional `since` (ISO8601 string) limits the plan to recent changes. It returns `{plan: [{action: create|update|delete, entityId, artifact, diff}]}`. It works like `terraform plan` from graph state.

## icg.plan-parameters

- `workspaceId` (string, required).
- `entityType` (string, required).
- `since` (string, ISO8601, optional): limits the plan to entities changed after this timestamp.
- Without `since`, it checks all entities of `entityType`.

## icg.plan-example

`icg.plan workspaceId="acme-api" entityType="cloudrun-service"` returns `{plan: [{action: "create", entityId: "new-api-prod", artifact: "new-api-prod.tf", diff: "+resource..."}, {action: "update", entityId: "acme-api-api-prod", artifact: "acme-api-api-prod.tf", diff: "@@ -2,3 +2,3 @@..."}]}`.

## icg.plan-errors

- Missing `workspaceId`: returns HTTP 404.
- Invalid `entityType`: returns HTTP 422.
- No template for `entityType`: returns HTTP 422 `"no templates registered"`.
- Database error: returns HTTP 500.

## icg.plan-antipatterns

Review every artifact diff in `icg.plan`. A `"delete"` action removes Terraform config and can affect production infrastructure. Do not replace `terraform plan` with `icg.plan`. `terraform plan` checks real provider state.

## icg.deploy-script-gen

`icg.deploy-script-gen` writes a shell script that applies compiled ICG artifacts in dependency order. It requires `workspaceId` and `entityType` (strings). Optional `outputPath` defaults to `docs/icg-artifacts/<workspaceId>/deploy.sh`. Optional `dryRun` (bool, default `false`) emits `terraform plan` instead of `apply`. It returns `{script_path, entities_count, dependency_order: [entityId]}`.

## icg.deploy-script-gen-parameters

- `workspaceId` (string, required).
- `entityType` (string, required).
- `outputPath` (string, optional).
- `dryRun` (bool, optional): default `false`. `true` runs `terraform plan`. `false` runs `terraform apply`.
- The script follows topological edge order (dependencies first).

## icg.deploy-script-gen-example

`icg.deploy-script-gen workspaceId="acme-api" entityType="cloudrun-service" dryRun=true` writes `deploy.sh` with `terraform plan` in dependency order. It returns `{script_path: "docs/icg-artifacts/acme-api/deploy.sh", entities_count: 3, dependency_order: ["base-infra", "db-prod", "api-prod"]}`.

## icg.deploy-script-gen-errors

- Missing `workspaceId`: returns HTTP 404.
- Invalid `entityType`: returns HTTP 422.
- Missing compiled artifacts: returns HTTP 422 `"no compiled artifacts found — run icg.codegen-compile first"`.
- Dependency cycle: returns HTTP 422 `"dependency cycle detected: <entities>"`.
- Database error: returns HTTP 500.

## icg.deploy-script-gen-antipatterns

Review `dependency_order` before you run the script. The tool rejects cycles, but transitive dependencies can still surprise you. Do not run `dryRun=false` in production without Kanban gate approval. Always run `icg.codegen-compile` first to avoid stale scripts.
