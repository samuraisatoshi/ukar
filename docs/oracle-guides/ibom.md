---
title: "ibom - Infrastructure Bill of Materials, verification, ports, and dependencies"
domain: tools
tags: [ibom, bom, infra, verify, port, deps, ukar-infra]
related_tools: [ibom_bill-of-materials, ibom_infra-verify, ibom_port-validate, ibom_service-deps]
search_phrases:
  - how to generate the infrastructure bill of materials for a workspace
  - how to verify that infrastructure exists and is healthy
  - how to validate service ports in Ukar
  - how to list infrastructure dependencies for a service
  - what is IBOM in Ukar and what does it do
  - how to audit infrastructure resources in an Ukar workspace
---

## ibom

IBOM (Infrastructure Bill of Materials) is the canonical inventory of all infrastructure resources in a workspace.

- `ibom_bill-of-materials workspaceId="W"` builds the full BOM. It lists provisioned resources (Cloud Run, SQL, Pub/Sub, GCS, IAM) with status and metadata.
- `ibom_infra-verify workspaceId="W"` checks that every resource in the manifest exists in the cloud and is healthy. It returns `{healthy: bool, issues: [{resource, issue}]}`.
- `ibom_port-validate workspaceId="W" service="S"` checks that declared service ports do not conflict with other services and remain reachable on the network.
- `ibom_service-deps workspaceId="W" service="S"` returns the cloud infrastructure dependencies that a service needs to run.

## ibom-parameters

- `ibom_bill-of-materials`: `workspaceId` is mandatory. `format` is optional (`json` or `markdown`, default `markdown`). `type` is optional and filters by resource type.
- `ibom_infra-verify`: `workspaceId` is mandatory. `service` is optional and limits the check to one service.
- `ibom_port-validate`: `workspaceId` and `service` are mandatory.
- `ibom_service-deps`: `workspaceId` and `service` are mandatory. `depth` is optional and sets transitive dependency depth (default `1`).

## ibom-example

```
# Generate the full workspace BOM
ibom_bill-of-materials workspaceId="UKAR" format="markdown"
# Returns: table with type, name, region, status, and last check for each resource

# Verify infrastructure health
ibom_infra-verify workspaceId="UKAR"
# Returns: {healthy: false, issues: [{resource:"cloud-run:ukar-worker", issue:"service not found — deploy required"}]}

# Verify one service only
ibom_infra-verify workspaceId="UKAR" service="ukar-core"

# Validate service ports
ibom_port-validate workspaceId="UKAR" service="ukar-core"
# Returns: {valid: true, port: 6583, conflicts: []}

# List infrastructure dependencies
ibom_service-deps workspaceId="UKAR" service="ukar-core" depth=2
# Returns: {deps: ["postgres:ukar-db", "secret:db-password", "pubsub:ukar-events", "gcs:ukar-artifacts"]}
```

## ibom-errors

- `ibom_bill-of-materials` without cloud credentials returns a BOM with `status:"unknown"` per resource and no HTTP error.
- `ibom_infra-verify` with a missing manifest returns `404` `"manifest not saved for service"`.
- `ibom_port-validate` with a port conflict returns `{valid: false, conflicts: [{service:"ukar-gateway", port:6583}]}` with no HTTP error.
- `ibom_service-deps` on a service without a manifest returns `404`.

## ibom-antipatterns

- Do not replace `terraform_list` with `ibom_bill-of-materials`. The BOM checks what exists in the cloud, while `terraform_list` shows what code declares. Use both.
- Do not skip `ibom_infra-verify` before a deploy. Checking resource existence prevents runtime failures.
- Do not ignore port conflicts from `ibom_port-validate`. Port collisions cause silent routing failures.
- Do not pass `depth=5` or higher to `ibom_service-deps` in large workspaces. Use `depth=1` or `depth=2` for focused analysis.
