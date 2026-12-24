---
title: "iac-lifecycle - Domain, workspace, and infrastructure apply lifecycle"
domain: tools
tags: [iac, apply, domain, workspace, lifecycle, state, ukar-infra]
related_tools: [iac_apply, iac_fail, iac_state-bootstrap, iac_domain-init, iac_domain-get, iac_domain-list, iac_domain-plan, iac_domain-dependency-order, iac_workspace-new, iac_workspace-list, iac_workspace-select, iac_workspace-delete]
search_phrases:
  - how to initialize an infrastructure domain in Ukar
  - how to apply terraform infrastructure in Ukar
  - how to plan infra changes before apply
  - how to create select or delete an infrastructure workspace
  - how to list domains and view dependency order
  - how to bootstrap terraform state in Ukar
---

## iac-lifecycle

Use these tools to manage the full lifecycle of infrastructure domains and workspaces.

- **State bootstrap:** `iac_state-bootstrap workspaceId="W" domain="<dom>"` initializes the Terraform state backend (GCS bucket and lock table) for a new domain. Run this first on every domain.
- **Domains:**
  - `iac_domain-init workspaceId="W" domain="<dom>" provider="<prov>"` creates domain files (`main.tf`, `variables.tf`, `outputs.tf`).
  - `iac_domain-get workspaceId="W" domain="<dom>"` returns domain metadata (provider, modules, last run).
  - `iac_domain-list workspaceId="W"` lists all domains with their status.
  - `iac_domain-plan workspaceId="W" domain="<dom>"` runs `terraform plan` and returns the resource diff.
  - `iac_domain-dependency-order workspaceId="W"` returns the topological apply order across domains (dependencies first).
- **Apply and fail:**
  - `iac_apply workspaceId="W" domain="<dom>"` applies the current plan for the domain.
  - `iac_fail workspaceId="W" domain="<dom>" reason="<reason>"` marks the domain as failed and blocks new applies.
- **Terraform workspaces:**
  - `iac_workspace-new workspaceId="W" domain="<dom>" name="<ws>"` creates a Terraform workspace such as `staging` or `prd`.
  - `iac_workspace-list workspaceId="W" domain="<dom>"` lists workspaces.
  - `iac_workspace-select workspaceId="W" domain="<dom>" name="<ws>"` selects the active workspace.
  - `iac_workspace-delete workspaceId="W" domain="<dom>" name="<ws>"` deletes a workspace. You cannot delete the active workspace.

## iac-lifecycle-parameters

- `iac_state-bootstrap`: `workspaceId` and `domain` are mandatory. `region` is optional (default `southamerica-east1`).
- `iac_domain-init`: `workspaceId`, `domain`, and `provider` (`google` or `azurerm`) are mandatory. `modules` is an optional list.
- `iac_domain-get`, `iac_domain-plan`, `iac_apply`, and `iac_fail`: `workspaceId` and `domain` are mandatory. `iac_fail` also needs `reason`.
- `iac_domain-list`: `workspaceId` is mandatory. `status` is optional and filters the list.
- `iac_domain-dependency-order`: `workspaceId` is mandatory.
- `iac_workspace-new`, `iac_workspace-select`, and `iac_workspace-delete`: `workspaceId`, `domain`, and `name` are mandatory.

## iac-lifecycle-example

```
# Complete sequence for a new domain
iac_state-bootstrap workspaceId="UKAR" domain="ukar-networking"
iac_domain-init workspaceId="UKAR" domain="ukar-networking" provider="google" modules=["vpc","firewall"]

# Show apply order across domains
iac_domain-dependency-order workspaceId="UKAR"
# Returns: ["ukar-networking", "ukar-storage", "ukar-core", "ukar-api"]

# Plan and apply
iac_domain-plan workspaceId="UKAR" domain="ukar-core"
# Returns: {add: 2, change: 1, destroy: 0, resources: [...]}
iac_apply workspaceId="UKAR" domain="ukar-core"

# Create and select the staging workspace
iac_workspace-new workspaceId="UKAR" domain="ukar-core" name="staging"
iac_workspace-select workspaceId="UKAR" domain="ukar-core" name="staging"
iac_apply workspaceId="UKAR" domain="ukar-core"

# Mark a domain as failed
iac_fail workspaceId="UKAR" domain="ukar-core" reason="apply stopped because of GCP quota limit"
```

## iac-lifecycle-errors

- `iac_state-bootstrap` on an initialized domain returns `409` `"state already bootstrapped"`.
- `iac_domain-init` with an invalid `provider` returns `422`.
- `iac_apply` without a prior `iac_domain-plan` returns `422` `"no plan available, run iac_domain-plan first"`.
- `iac_apply` on a domain in `failed` state returns `423` `"domain in failed state, resolve with iac_fail or manual intervention"`.
- `iac_workspace-delete` on the active workspace returns `422` `"cannot delete active workspace, select another first"`.
- `iac_domain-dependency-order` with a dependency cycle returns `{valid: false, cycle: [...]}` with no HTTP error.

## iac-lifecycle-antipatterns

- Do not run `iac_apply` before you review `iac_domain-plan` output. An apply can destroy unexpected resources.
- Never skip `iac_state-bootstrap`. Without a remote state backend, local state diverges in CI/CD.
- Follow the order from `iac_domain-dependency-order`. Out-of-order applies break cross-domain references.
- Do not run `iac_workspace-delete` before you migrate state manually. Deleted workspace resources remain orphaned in the cloud.
