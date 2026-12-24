---
title: "deploy-manifest-core - CRUD and auditing of deploy manifests in Ukar"
domain: tools
tags: [deploy, manifest, infra, validate, audit, sync, ukar-infra]
related_tools: [deploy_manifest-get, deploy_manifest-list, deploy_manifest-save, deploy_manifest-validate, deploy_manifest-audit, deploy_manifest-sync]
search_phrases:
  - how to get or list deploy manifests in Ukar
  - how to save or update a deploy manifest
  - how to validate a deploy manifest before apply
  - how to audit a deploy manifest for compliance and security
  - how to sync a deploy manifest with the target environment
  - what a deploy manifest is in Ukar and how it works
---

## deploy-manifest-core

A deploy manifest is the central YAML document that defines how Ukar deploys a service. It specifies services, env vars, IAM, networks, flags, and workload settings. All deploy operations start from a versioned manifest.

- `deploy_manifest-get` returns the full manifest for one service.
- `deploy_manifest-list` lists all manifests in a workspace.
- `deploy_manifest-save` creates or updates a manifest. Put `service`, `env`, `workload_type` (`cloud-run`, `go-binary`, or `static-site`), and all other fields inside the `manifest` object (CD-1168). The manifest also holds shared-governance fields: `owner_workspace_id`, `consumers`, and `platform_owned` (EP-117). See **deploy-shared-governance** for ownership rules.
- `deploy_manifest-validate` checks structure against the canonical schema and returns `{valid: bool, errors: [...]}`.
- `deploy_manifest-audit` checks security and compliance rules, such as broad IAM, plain-text secrets, and open networks. It returns `{findings: [{severity, rule, field, message}]}`.
- `deploy_manifest-sync` applies the manifest to the target environment via reconciliation. It is idempotent and returns a diff from the previous state.

## deploy-manifest-core-parameters

- `deploy_manifest-get`, `deploy_manifest-validate`, `deploy_manifest-audit`: require `workspaceId` and `service`.
- `deploy_manifest-list`: requires `workspaceId`. Accepts optional `env` filter.
- `deploy_manifest-save`: takes only `manifest` (object). Put required `service` and `env` inside `manifest`, or it returns 400 `"service and env are required"`. Optional fields inside `manifest`:
  - `workload_type` (default `cloud-run`)
  - `owner_workspace_id` (auto-assigned to caller if omitted)
  - `consumers` (default `[]`)
  - `platform_owned` (boolean)
- `deploy_manifest-sync`: requires `workspaceId`, `service`, and `env`. Accepts optional `dry_run` (simulate without applying) and `force` (bypass deploy lock; use with care).

## deploy-manifest-core-example

```
# Get the manifest for one service
deploy_manifest-get workspaceId="UKAR" service="ukar-core"
# Returns: {service: "ukar-core", version: "1.2.0", services: [...], env_vars: {...}, iam: [...]}

# List manifests in a workspace
deploy_manifest-list workspaceId="UKAR" env="dev"

# Save a manifest (put service, env, and workload_type inside manifest; ownership is optional)
deploy_manifest-save manifest={"service":"ukar-core","env":"dev","workload_type":"cloud-run","env_vars":[...],"owner_workspace_id":"acme-api","consumers":["acme-web"]}
# Missing service or env inside manifest returns 400 "service and env are required"

# Validate before apply
deploy_manifest-validate workspaceId="UKAR" service="ukar-core"
# Returns: {valid: true, errors: []}

# Audit compliance
deploy_manifest-audit workspaceId="UKAR" service="ukar-core"
# Returns: {findings: [{severity:"high", rule:"no-plain-secrets", field:"env_vars.DB_PASSWORD", message:"env var should reference a secret, not plain value"}]}

# Sync with target environment (dry run first)
deploy_manifest-sync workspaceId="UKAR" service="ukar-core" env="dev" dry_run=true
# Then apply:
deploy_manifest-sync workspaceId="UKAR" service="ukar-core" env="dev"
```

## deploy-manifest-core-errors

- `deploy_manifest-get` for a missing service returns 404.
- `deploy_manifest-save` without `service` or `env` inside `manifest` returns 400 `"service and env are required"` (CD-1168).
- `deploy_manifest-save` by a non-owner returns 403 (EP-117 hard block). Only the orchestrator can write `platform_owned` manifests.
- `deploy_manifest-save` with an invalid `workload_type` returns 422.
- `deploy_manifest-save` with an invalid schema returns 422 with the field name and message.
- `deploy_manifest-validate` returns `{valid: false, errors: [...]}` with HTTP 200. Check the `valid` field.
- `deploy_manifest-audit` without a saved manifest returns 404.
- `deploy_manifest-sync` without a configured cloud provider returns 422 `"no cloud provider configured for env"`.
- `deploy_manifest-sync` without deploy permission returns 403.
- `deploy_manifest-sync` with an active lock and `force=false` returns 423 `"deploy lock active"`.

## deploy-manifest-core-antipatterns

- Do not call `deploy_manifest-save` before `deploy_manifest-validate`. An invalid manifest can block the pipeline.
- Do not call `deploy_manifest-sync` without `dry_run=true` on the first production run. Review the diff first.
- Do not treat `deploy_manifest-audit` as a passive checklist. Block deploy on `high` findings via `deploy_gate-fail` or `deploy_gate-pass`.
- Do not confuse `deploy_manifest-sync` with `deploy_manifest-save`. Save stores the manifest; sync applies it to the live environment.
