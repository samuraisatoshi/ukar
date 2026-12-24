---
title: "terraform-ops — read, write, and validate Terraform resources in Ukar"
domain: tools
tags: [terraform, iac, resource, vars, validate, ukar-infra]
related_tools: [terraform_get, terraform_set, terraform_list, terraform_validate, terraform_vars-get, terraform_vars-set, terraform_add-resource]
search_phrases:
  - how to read or write terraform configuration in Ukar
  - how to add a terraform resource to an infra domain
  - how to validate terraform configuration before apply
  - how to list terraform resources in a domain
  - how to read or update terraform variables in Ukar
  - which tool manages terraform resources in Ukar
---

## terraform-ops

Governance rule: do not start new infrastructure by writing HCL directly. Follow the `icg-lifecycle` wizard first: declare in the ICG graph, pass gate and compliance checks, then run codegen. Terraform/HCL serves as the codegen target and apply step (step 5). Manual HCL edits followed by late ICG registration cause drift and skip gates.

These tools manage Terraform configurations inside Ukar infra domains:

- `terraform_get`: returns the HCL definition of one resource.
- `terraform_set`: creates or updates a resource (idempotent).
- `terraform_list`: lists all domain resources with type and name.
- `terraform_validate`: runs `terraform validate` and returns `{valid: bool, errors: [...]}`.
- `terraform_vars-get`: returns `terraform.tfvars` or `variables.tf` content.
- `terraform_vars-set`: merges variable updates into the vars file instead of replacing it.
- `terraform_add-resource`: adds a new Terraform resource block to the domain.

## terraform-ops-parameters

- `terraform_get`: requires `workspaceId`, `domain`, and `resource` (for example, `google_cloud_run_service.ukar_core`).
- `terraform_set`: requires `workspaceId`, `domain`, `resource`, and `body` (object of HCL attributes).
- `terraform_list`: requires `workspaceId` and `domain`. Optional: `type` to filter by resource type.
- `terraform_validate`: requires `workspaceId` and `domain`.
- `terraform_vars-get`: requires `workspaceId` and `domain`.
- `terraform_vars-set`: requires `workspaceId`, `domain`, and `vars` (key/value object). Optional: `file` (`tfvars` or `variables`, default `tfvars`).
- `terraform_add-resource`: requires `workspaceId`, `domain`, `type` (for example, `google_cloud_run_service`), `name`, and `attrs`.

## terraform-ops-example

```
# List resources in the ukar-core domain
terraform_list workspaceId="UKAR" domain="ukar-core"
# Returns: [{type:"google_cloud_run_service", name:"ukar_core"}, {type:"google_secret_manager_secret", name:"db_password"}, ...]

# Read one resource
terraform_get workspaceId="UKAR" domain="ukar-core" resource="google_cloud_run_service.ukar_core"

# Add a new resource
terraform_add-resource workspaceId="UKAR" domain="ukar-core" type="google_pubsub_topic" name="events" attrs={"project":"${var.project_id}","name":"ukar-events"}

# Update variables
terraform_vars-set workspaceId="UKAR" domain="ukar-core" vars={"region":"southamerica-east1","min_instances":1}

# Validate before apply
terraform_validate workspaceId="UKAR" domain="ukar-core"
# Returns: {valid: true, errors: []}
```

## terraform-ops-errors

- Unknown `resource` in `terraform_get` returns 404.
- Invalid `body` (missing required attribute) in `terraform_set` returns 422 (`"invalid resource body"`).
- HCL syntax error in `terraform_validate` returns `{valid: false, errors: ["Error on line 12: ..."]}` rather than an HTTP error.
- Undeclared variable in `terraform_vars-set` returns 422 (`"undeclared variable"`).
- Unknown provider `type` in `terraform_add-resource` returns 422.
- `terraform_list` on an unbootstrapped domain returns 404 (`"domain not initialized, run iac_state-bootstrap"`).

## terraform-ops-antipatterns

- Do not update production resources with `terraform_set` before running `terraform_validate` and `iac_domain-plan`.
- Do not store secrets with `terraform_vars-set`. Reference Secret Manager with `data.google_secret_manager_secret_version`.
- Do not duplicate an existing resource name with `terraform_add-resource`. It overwrites the existing resource.
- Do not treat `terraform_validate` as equal to `terraform plan`. Validate checks syntax and types only, not drift or state conflicts.
