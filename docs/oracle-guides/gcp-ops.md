---
title: "gcp-ops - GCP resources, IAM bindings, and region recommendations in Ukar"
domain: tools
tags: [gcp, resource, iam, region, cloud, ukar-infra]
related_tools: [gcp-resource-create, gcp-resource-list, gcp-resource-delete, gcp-iam-bind, gcp-region-advisor, infra-region-advisor]
search_phrases:
  - how to create or list GCP resources via Ukar
  - how to delete a GCP resource in Ukar
  - how to add an IAM binding to a GCP resource
  - how to choose the best GCP region for a service in Ukar
  - which infrastructure region to use for a new service
  - how to manage GCP cloud resources through the Ukar orchestrator
---

## gcp-ops

**Governance (read first):** Do not start here to provision new resources.
Follow the `icg-lifecycle` declare-first wizard: declare in the ICG graph, pass gate and compliance checks, run codegen, then apply.
These `gcp-*` tools belong to step 5 (apply) and point operations (IAM and region selection).
Creating live resources without declaring them in ICG causes drift and skips policy gates.

These tools manage GCP resources and IAM policies directly through Ukar:
- `gcp-resource-create workspaceId="W" type="<type>" name="<name>" config=<obj>`: Creates a GCP resource (such as Cloud Run, Pub/Sub, or SQL) and returns `{resource_id, status, self_link}`.
- `gcp-resource-list workspaceId="W" type="<type>"`: Lists resources of that type in the workspace project.
- `gcp-resource-delete workspaceId="W" type="<type>" name="<name>"`: Deletes the resource permanently.
- `gcp-iam-bind workspaceId="W" resource="<self_link>" member="<email>" role="<role>"`: Adds an IAM binding to a resource.
- `gcp-region-advisor workspaceId="W" service="<name>" requirements=<obj>`: Recommends the best GCP region based on latency, compliance, and cost.
- `infra-region-advisor workspaceId="W"`: Recommends the workspace infrastructure region based on configured services.

## gcp-ops-parameters

- `gcp-resource-create`: Requires `workspaceId`, `type` (for example `cloud_run_service`, `pubsub_topic`, or `sql_instance`), and `name`. Accepts resource `config` object and optional `region` (defaults to workspace region).
- `gcp-resource-list`: Requires `workspaceId` and `type`. Optional `region`.
- `gcp-resource-delete`: Requires `workspaceId`, `type`, and `name`. Optional boolean `force` deletes resources with dependents.
- `gcp-iam-bind`: Requires `workspaceId`, `resource` (`self_link` or name), `member` (for example `serviceAccount:sa@proj.iam`), and `role` (for example `roles/run.invoker`).
- `gcp-region-advisor`: Requires `workspaceId` and `service`. Optional `requirements` object accepts `latency`, `data_residency`, and `budget`.
- `infra-region-advisor`: Requires `workspaceId`.

## gcp-ops-example

```
# List Cloud Run services in the project
gcp-resource-list workspaceId="UKAR" type="cloud_run_service"

# Create a Pub/Sub topic
gcp-resource-create workspaceId="UKAR" type="pubsub_topic" name="ukar-events" config={"message_retention_duration":"604800s"}

# Add an IAM binding
gcp-iam-bind workspaceId="UKAR" resource="projects/proj/topics/ukar-events" member="serviceAccount:ukar-core@proj.iam.gserviceaccount.com" role="roles/pubsub.publisher"

# Recommend a region for a new service
gcp-region-advisor workspaceId="UKAR" service="ukar-worker" requirements={"data_residency":"BR","latency":"low"}
# Returns: {recommended:"southamerica-east1", reason:"lowest latency to BR + LGPD compliant region"}

# Delete an obsolete resource
gcp-resource-delete workspaceId="UKAR" type="pubsub_topic" name="ukar-legacy-events"
```

## gcp-ops-errors

- `gcp-resource-create` with an unsupported `type` returns 422 `"unsupported resource type"`.
- `gcp-resource-create` without project permission returns 403.
- `gcp-resource-delete` for a missing resource returns 404.
- `gcp-resource-delete` with active dependents and `force=false` returns 422 `"resource has dependents"`.
- `gcp-iam-bind` with an invalid `role` returns 422 `"unknown IAM role"`.
- `gcp-iam-bind` without `resourcemanager.projects.setIamPolicy` returns 403.
- `gcp-region-advisor` without a configured cloud project returns 422 `"no cloud project for workspace"`.

## gcp-ops-antipatterns

- Do not run `gcp-resource-delete force=true` until you confirm the resource is obsolete. Deletion is irreversible.
- Do not bind primitive IAM roles (`roles/owner`, `roles/editor`). Use granular roles.
- Do not create GCP resources before running `gcp-region-advisor`. Region choice impacts latency, compliance (LGPD/GDPR), and long-term cost.
- Do not use `gcp-resource-create` for resources managed by Terraform. Use `terraform_add-resource` and `iac_apply` to keep state managed.
