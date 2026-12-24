---
title: "deploy-manifest-config - configure services, env vars, flags, IAM, and networks in a manifest"
domain: tools
tags: [deploy, manifest, service, env-var, iam, flag, network, workload, group, ukar-infra]
related_tools: [deploy_manifest-add-service, deploy_manifest-add-env-var, deploy_manifest-remove-env-var, deploy_manifest-add-flag, deploy_manifest-remove-flag, deploy_manifest-add-iam, deploy_manifest-add-sa, deploy_manifest-add-subscription, deploy_manifest-set-network, deploy_manifest-set-workload, deploy_manifest-set-use-groups, deploy_manifest-target-set, deploy_manifest-env-var-scan, deploy_manifest-group-list, deploy_manifest-group-show, deploy_manifest-patch, deploy_manifest-retire]
search_phrases:
  - how to add a service or environment variable to a deploy manifest
  - how to configure IAM service account or subscription in a manifest
  - how to set network workload or deploy target in a manifest
  - how to delete a flag or env var from a deploy manifest
  - how to list manifest groups and inspect group details
  - how to scan environment variables referenced in code for a manifest
  - how to replace or delete the service account of a manifest without losing secret references
  - how to change one part of a manifest with deploy_manifest-patch and see the change before write
  - how to retire a stale manifest with a saved copy and delete its graph entity with deploy_manifest-retire
  - why the graph makes the entity of a stale service again and how to stop it
  - why a static site has two entities in the graph and how retire deletes both
---

## deploy-manifest-config

These tools make atomic edits to a manifest without rewriting the full document.

### Services and env vars
- `deploy_manifest-add-service` adds a service definition.
- `deploy_manifest-add-env-var` adds or updates an env var.
- `deploy_manifest-remove-env-var` deletes an env var.
- `deploy_manifest-env-var-scan` scans source code and returns referenced env var names without values.

### Flags, IAM, and subscriptions
- `deploy_manifest-add-flag` adds a feature flag.
- `deploy_manifest-remove-flag` deletes a feature flag.
- `deploy_manifest-add-iam` adds an IAM binding.
- `deploy_manifest-add-sa` adds a service account.
- `deploy_manifest-add-subscription` registers a Pub/Sub subscription.

### Network, workload, targets, and groups
- `deploy_manifest-set-network` sets VPC, subnet, and ingress.
- `deploy_manifest-set-workload` sets CPU, memory, and replica limits.
- `deploy_manifest-set-use-groups` links resource groups.
- `deploy_manifest-target-set` sets the deploy target (Cloud Run, GKE, or VM).
- `deploy_manifest-group-list` lists all groups in a workspace.
- `deploy_manifest-group-show` returns the services inside one group.

## deploy-manifest-config-parameters

- `deploy_manifest-add-service`: requires `workspaceId`, `service`, and `service_spec` (`{name, version}`, not `entry` or `{name, image, port}`). Optional fields: `env` (string) and `dry_run` (boolean). When the IaC config registry is active, `service_spec.name` needs a record from `iac_config-manage action="upsert"`. Otherwise it returns 422.
- `deploy_manifest-add-env-var`: requires `workspaceId`, `service`, `key`, and `value`. Optional `secret_ref` boolean marks a Secret Manager reference.
- `deploy_manifest-remove-env-var` and `deploy_manifest-remove-flag`: require `workspaceId`, `service`, and `key` or `flag`.
- `deploy_manifest-add-iam`: requires `workspaceId`, `service`, `member`, and `role`.
- `deploy_manifest-add-sa`: requires `workspaceId`, `service`, and `account`.
- `deploy_manifest-add-subscription`: requires `workspaceId`, `service`, `topic`, and `subscription`. Accepts optional `push_endpoint`.
- `deploy_manifest-set-network`: requires `workspaceId`, `service`, and `network` (`{vpc, subnet, ingress: internal|external}`).
- `deploy_manifest-set-workload`: requires `workspaceId`, `service`, and `workload` (`{cpu, memory, min_instances, max_instances}`).
- `deploy_manifest-target-set`: requires `workspaceId`, `service`, and `target` (`{platform: cloudrun|gke|vm, region}`).
- `deploy_manifest-env-var-scan`: requires `workspaceId` and `service`.
- `deploy_manifest-group-list`: requires `workspaceId`.
- `deploy_manifest-group-show`: requires `workspaceId` and `group`.

## deploy-manifest-config-example

```
# Add a service to the manifest (run iac_config-manage action="upsert" first for governance)
deploy_manifest-add-service workspaceId="UKAR" service="ukar-core" env="qa" service_spec={"name":"ukar-core","version":"v1.2.3"}

# Add an env var that references Secret Manager
deploy_manifest-add-env-var workspaceId="UKAR" service="ukar-core" key="DB_PASSWORD" value="projects/proj/secrets/db-password" secret_ref=true

# Delete an obsolete env var
deploy_manifest-remove-env-var workspaceId="UKAR" service="ukar-core" key="OLD_API_KEY"

# Add a feature flag
deploy_manifest-add-flag workspaceId="UKAR" service="ukar-core" flag="oracle_v2" enabled=false

# Add an IAM binding
deploy_manifest-add-iam workspaceId="UKAR" service="ukar-core" member="serviceAccount:ukar@proj.iam.gserviceaccount.com" role="roles/secretmanager.secretAccessor"

# Set workload settings for Cloud Run
deploy_manifest-set-workload workspaceId="UKAR" service="ukar-core" workload={"cpu":"1","memory":"512Mi","min_instances":1,"max_instances":3}

# Set the deploy target
deploy_manifest-target-set workspaceId="UKAR" service="ukar-core" target={"platform":"cloudrun","region":"southamerica-east1"}

# Scan env vars referenced in source code
deploy_manifest-env-var-scan workspaceId="UKAR" service="ukar-core"
# Returns: {referenced: ["DB_PASSWORD", "UKAR_API_TOKEN", "OLLAMA_HOST"], missing_in_manifest: ["OLLAMA_HOST"]}

# List manifest groups
deploy_manifest-group-list workspaceId="UKAR"
```

## deploy-manifest-config-errors

- `deploy_manifest-add-service` without `service` or `service_spec.name` returns 400 `"service and service_spec.name are required"`.
- `deploy_manifest-add-service` without a governance record returns 422. Run `iac_config-manage action="upsert"` first.
- `deploy_manifest-add-env-var` with an empty `key` returns 400.
- `deploy_manifest-remove-env-var` with a missing `key` returns 404 `"env var not found"`.
- `deploy_manifest-add-iam` with an invalid `role` returns 422 `"unknown IAM role"`.
- `deploy_manifest-set-workload` with an unsupported `cpu` value returns 422.
- `deploy_manifest-target-set` with an unknown `platform` returns 422 `"unsupported platform"`.
- `deploy_manifest-env-var-scan` without a saved manifest returns 404.
- `deploy_manifest-group-show` with an unknown group returns 404.

## deploy-manifest-config-antipatterns

- Do not pass plain-text secret values to `deploy_manifest-add-env-var`. Set `secret_ref=true` and pass the Secret Manager path.
- Do not bind primitive IAM roles (`roles/owner`, `roles/editor`). Use granular roles so audit does not report a `high` finding.
- Do not set `ingress=external` without justification. Use `internal` for internal Ukar services.
- Do not save env vars before you run `deploy_manifest-env-var-scan`. The scan finds keys missing from the manifest and prevents runtime errors.

## deploy-manifest-patch

`deploy_manifest-patch` updates one part of a stored manifest in one operation. It loads the stored manifest and writes it back, keeping all stored secret references intact.

Supported `op` values are:
- `add-env-var`, `remove-env-var`
- `add-flag`, `remove-flag`
- `add-iam`, `add-service`
- `add-sa`, `set-sa`, `remove-sa`

`set-sa` leaves exactly one account in the list. `remove-sa` deletes one account from the list. Both ops return `change` (`before` and `after` lists) and `audit_recorded`. They also write an audit entry in the graph event history of the service entity.

Use `deploy_manifest-patch` instead of `deploy_manifest-save` to edit an existing manifest. `deploy_manifest-get` masks secrets as `***`. `deploy_manifest-save` returns 422 when a secret env var contains `***`.

## deploy-manifest-patch-parameters

`deploy_manifest-patch` requires `service`, `env`, `op`, and `value` (an object). Optional boolean `dry_run` works only for `set-sa` and `remove-sa`. A dry run writes nothing and returns `{dry_run: true, ok: true, change: {before, after}}`. Other ops ignore `dry_run`.

Fields inside `value` depend on `op`:
- `add-env-var`: `key`, `value`, `secret`
- `add-flag`: `name`, `enabled`
- `add-iam`: `member`, `role`
- `add-service`: `name`, `version`
- `remove-env-var`: `key`
- `remove-flag`: `name`
- `add-sa`, `set-sa`, `remove-sa`: `service_account`

The tool takes the workspace from the caller scope, not from a parameter.

## deploy-manifest-patch-example

```
# Preview the change without writing
deploy_manifest-patch service="core-api" env="dev" op="set-sa" value={"service_account":"new@my-project.iam.gserviceaccount.com"} dry_run=true
```

Dry-run response: `{dry_run: true, ok: true, change: {before: ["old@my-project.iam.gserviceaccount.com"], after: ["new@my-project.iam.gserviceaccount.com"]}}`.

```
# Apply the change so the list holds one account
deploy_manifest-patch service="core-api" env="dev" op="set-sa" value={"service_account":"new@my-project.iam.gserviceaccount.com"}
# Returns: masked manifest, change: {before: [...], after: [...]}, audit_recorded: true

# Delete one account from the list
deploy_manifest-patch service="core-api" env="dev" op="remove-sa" value={"service_account":"old@my-project.iam.gserviceaccount.com"}
# Missing account returns 422
```

## deploy-manifest-patch-errors

- Unknown `op` returns 400 `"unknown op"` with the valid op list.
- `set-sa` or `remove-sa` with empty `value.service_account` returns 400 `"value.service_account required for <op>"`.
- `remove-sa` with an account absent from the list returns 422.
- Missing stored manifest for `service` and `env` returns 404.
- A non-owner workspace returns 403, matching `deploy_manifest-add-sa`.
- A real `set-sa` or `remove-sa` call without an audit trail returns 503 and writes nothing. A dry run needs no audit trail.
- If the manifest update succeeds but the audit write fails, the tool returns 200. It sets `audit_recorded: false` and logs an error.
- A no-op call (such as `set-sa` with the same sole account) returns 200 with equal `before` and `after` and `audit_recorded: false`.

## deploy-manifest-patch-antipatterns

- Do not paste `deploy_manifest-get` output into `deploy_manifest-save`. Masked secrets (`***`) cause 422.
- Do not use `deploy_manifest-save` to edit one field. It replaces the full manifest; use `deploy_manifest-patch`.
- Do not use `deploy_manifest-add-sa` to replace an account. It appends an extra account; use `set-sa`.
- Do not run `set-sa` or `remove-sa` without a `dry_run` check when the current list is uncertain.
- Do not pass `***` as `value` for a secret env var in `add-env-var`. The tool does not reject it yet.

## deploy-manifest-retire

`deploy_manifest-retire` retires a stale manifest in one call. It runs four steps in order: `archive`, `delete-manifest`, `remove-entity`, and `audit`.
- `archive` stores a full, immutable copy of the manifest with its real secret references. No read tool exposes this table.
- `delete-manifest` deletes the manifest.
- `remove-entity` deletes the service graph entity and its edges. It keeps secret entities. A static site uses type `firebase_hosting_site`, while older derivations created a `service` entity. This step deletes both if present.
- `audit` writes one graph event entry with `reason`, a masked manifest copy, and `archive_id`.

Graph derivation reads existing manifests, so it does not recreate retired entities. This tool never calls a cloud API.

## deploy-manifest-retire-parameters

`deploy_manifest-retire` requires `service`, `env`, and `reason`. `reason` must contain 1 to 500 bytes after trimming spaces.

Optional boolean `dry_run` writes nothing. It lists the steps, entities, and edges that a real call deletes. A dry run needs the same ownership check as a real call. It needs only the manifest store and the graph.

Response fields include `ok`, `dry_run`, `service`, `env`, `reason`, `steps`, `entity_id`, `entity_ids`, `entity_removed`, `edge_ids`, and `audit_recorded`. A real call also returns `archive_id`.
- Missing entities skip `remove-entity` and set `entity_removed` to `false`.
- `entity_ids` is always an array, never `null`. It holds every deleted or previewed entity.
- A static site can list two entities: `firebase_hosting_site` and the older `service` entity.
- `entity_id` holds the first entry in `entity_ids`.

The tool takes the workspace from the caller scope, not from a parameter. It retires one manifest at a time and accepts no wildcards.

## deploy-manifest-retire-example

```
# Preview what a real call deletes without writing
deploy_manifest-retire service="old-api" env="dev" reason="replaced by new-api, nobody deploys it" dry_run=true
# Returns: {dry_run: true, ok: true, service: "old-api", env: "dev", reason: "...", steps: ["archive", "delete-manifest", "remove-entity", "audit"], entity_id: "dev:service:old-api", entity_ids: ["dev:service:old-api"], entity_removed: false, edge_ids: ["..."], audit_recorded: false}

# Retire the manifest
deploy_manifest-retire service="old-api" env="dev" reason="replaced by new-api, nobody deploys it"
# Returns: {dry_run: false, ok: true, ..., archive_id: "<uuid>", entity_ids: ["dev:service:old-api"], entity_removed: true, edge_ids: ["..."], audit_recorded: true}

# Static site: deletes both the new entity type and the older service entity
deploy_manifest-retire service="old-web" env="dev" reason="the site moved to the new portal" dry_run=true
# Returns: {dry_run: true, ok: true, ..., entity_id: "dev:firebase_hosting_site:old-web", entity_ids: ["dev:firebase_hosting_site:old-web", "dev:service:old-web"], entity_removed: false, ...}

# After 409 at remove-entity, delete each remaining entity manually
icg_entity-delete id="dev:service:old-api" reason="finish the retire of old-api" cascade=true
```

## deploy-manifest-retire-errors

- Empty `service` or `env` returns 400.
- Empty, whitespace-only, or over-500-byte `reason` returns 422 before any read or write.
- Missing manifest for `service` and `env` returns 404.
- Non-owner workspace returns 403 for both real calls and dry runs.
- A failing step returns 409 and states the step and remaining state. It omits internal cause details and logs the cause at error level.
  - Failure at `archive`: nothing changes.
  - Failure at `delete-manifest`: manifest and archive row remain.
  - Failure at `remove-entity`: the manifest is gone, the archive row remains, and the message lists each previewed entity.
- Missing required port returns 503 with generic `"internal error"` and changes nothing. The core log holds the detail. Real calls need manifest store, archive, graph, and audit trail. Dry runs need manifest store and graph.
- If the audit write fails after retire, the tool returns 200 with `audit_recorded: false` and logs an error.

## deploy-manifest-retire-antipatterns

- Do not delete a stale service entity with `icg_entity-delete` alone. The next derivation recreates it while the manifest exists.
- Do not call `deploy_manifest-retire` without `dry_run=true` first when the target manifest or edges are uncertain.
- Do not retry `deploy_manifest-retire` after a 409 at `remove-entity`. The tool already deleted the manifest, so retry returns 404. Run `icg_entity-delete` with `cascade=true` for each listed entity ID.
- After a 409 at `delete-manifest`, the manifest remains. A retry writes a second archive row.
- Do not look for a restore or archive-read tool. None exists. Recreating a manifest with `deploy_manifest-save` creates an unlinked copy.
- Do not put secrets in `reason`. The reason enters the graph event history.
- Do not expect derivation to mutate an existing entity. Older `service` entities for static sites stay beside the new entity. Run `icg_entity-retype` before first derivation, or retire the manifest to delete both.
