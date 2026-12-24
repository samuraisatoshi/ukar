---
title: "iac-drift - Detect, audit, and mark infrastructure drift"
domain: tools
tags: [iac, drift, audit, fence, mutable, ukar-infra]
related_tools: [iac_drift-detect, iac_drift-latest, iac_mark-drifted, iac_fence-audit, iac_mutable-fields-audit]
search_phrases:
  - how to detect drift between terraform state and real infrastructure
  - how to view the latest drift detected in an infra domain
  - how to manually mark a domain as drifted in Ukar
  - how to audit mutable fields that cause silent drift
  - how to check whether infra resources stay inside defined fence limits
  - what to do when infra diverges from desired state in Ukar
---

## iac-drift

Use these tools to detect, record, and audit differences between Terraform state and real cloud infrastructure.

- `iac_drift-detect workspaceId="W" domain="<dom>"` compares state against the cloud API. It returns drifted resources: `{drifted: [{resource, field, expected, actual}]}`.
- `iac_drift-latest workspaceId="W" domain="<dom>"` returns the last drift result without running a new check. Use it for dashboards.
- `iac_mark-drifted workspaceId="W" domain="<dom>" resource="<name>" reason="<reason>"` manually marks a resource as drifted. Use it when a change is intentional and not yet in code.
- `iac_fence-audit workspaceId="W" domain="<dom>"` checks domain resources against compliance fences. Fences cover allowed regions, instance sizes, and mandatory labels.
- `iac_mutable-fields-audit workspaceId="W" domain="<dom>"` finds fields that Terraform ignores for drift, such as `lifecycle.ignore_changes`. It returns potentially drifted fields that need manual review.

## iac-drift-parameters

- `iac_drift-detect`: `workspaceId` and `domain` are mandatory. `resource` is optional and limits the check to one resource.
- `iac_drift-latest`: `workspaceId` and `domain` are mandatory.
- `iac_mark-drifted`: `workspaceId`, `domain`, `resource`, and `reason` are mandatory.
- `iac_fence-audit`: `workspaceId` and `domain` are mandatory. `policy` is optional and selects a fence policy name instead of the workspace default.
- `iac_mutable-fields-audit`: `workspaceId` and `domain` are mandatory.

## iac-drift-example

```
# Detect drift in the ukar-core domain
iac_drift-detect workspaceId="UKAR" domain="ukar-core"
# Returns: {drifted: [{resource:"google_cloud_run_service.ukar_core", field:"spec.template.spec.containers[0].resources.limits.memory", expected:"512Mi", actual:"1Gi"}]}

# Read the latest drift without running a new check
iac_drift-latest workspaceId="UKAR" domain="ukar-core"
# Returns the same format with the timestamp of the last check

# Manually mark intentional drift
iac_mark-drifted workspaceId="UKAR" domain="ukar-core" resource="google_cloud_run_service.ukar_core" reason="memory increased manually during incident; formalize in CD-1090"

# Audit compliance fences
iac_fence-audit workspaceId="UKAR" domain="ukar-core"
# Returns: {violations: [{resource:"...", rule:"region must be southamerica-east1", actual:"us-central1"}]}

# Audit mutable fields that Terraform ignores
iac_mutable-fields-audit workspaceId="UKAR" domain="ukar-core"
# Returns: {mutable_fields: [{resource:"...", field:"labels", ignored_by_lifecycle:true}]}
```

## iac-drift-errors

- `iac_drift-detect` without cloud credentials returns `401`.
- `iac_drift-detect` on a domain without state bootstrap returns `404` `"domain not initialized"`.
- `iac_drift-latest` without a prior detection returns `404` `"no drift history for domain"`.
- `iac_mark-drifted` without `reason` returns `400`.
- `iac_fence-audit` without a fence policy returns `422` `"no fence policy defined for workspace — use iac_config-schema-init"`.
- `iac_mutable-fields-audit` returns an empty list when no `lifecycle.ignore_changes` exists. This is not an error.

## iac-drift-antipatterns

- Do not use `iac_drift-latest` instead of `iac_drift-detect` for apply decisions. The cached result can be stale.
- Do not ignore `iac_fence-audit` violations. Fix compliance violations before the next apply.
- Do not call `iac_mark-drifted` without a `reason` that references the card or incident. The audit trail is mandatory.
- Do not assume `iac_drift-detect` catches every divergence. Terraform ignores fields in `lifecycle.ignore_changes`. Run `iac_mutable-fields-audit` to check them.
