---
title: shared resource graph (ICG) guide
namespace: oracle
tags: [icg, graph, shared-resource, derive-consumers, discover, secret-manager, parameter-manager, preflight, consumers, platform-owned]
domain: tools
search_phrases:
  - how Ukar detects which resources are shared between services
  - derive-consumers populate ICG graph from manifests
  - shared-resource-missing skip discovery never ran
  - why preflight reports no shared resources consumed
  - icg discover secret config_param dev prod
---

## shared-resource-graph

A shared resource in Ukar is observed data, not a declaration. It is an infra graph (ICG) entity of a platform type. Two or more services in the same `env` must have `uses` edges to it.

Platform types: `secret`, `config_param`, `bucket`, `pubsub_topic`, `redis`, `artifact_registry`, and `service_account`.

A resource with one consumer is private to that service. Sharing checks do not apply to it. Ownership comes from `metadata.owner_workspace_id`. Without a declared owner, the platform owns the resource, and no component creates it.

The previous model required `Ownership.platform_owned` in manifests. That model failed because Secret Manager and Parameter Manager exist once per project and share across all services without manifests. They are not Cloud Run workloads. Three checks returned "no platform-owned resource" for 100% of manifests.

Derivation (`icg.derive-consumers`) records what manifests declare. Discovery (`icg.discover`) records what exists in the cloud. The two steps complement each other and never replace each other.

## shared-resource-graph-parameters

`icg.derive-consumers` populates the graph from existing manifests without manual per-service declarations:

- `env`: required string. An empty value returns 400 `"env is required"`.
- `workspace_id`: optional string. Falls back to header `X-Ukar-Workspace`, then the boot workspace. If the workspace has no derivation config, the tool returns 503 `"consumer derivation not configured"`.
- An env var with `Secret:true` and value `<name>[:<version>]` creates entity `secret` with ID `<env>:secret:<name>` and a `uses` edge from `<env>:service:<service>`.
- An env var whose key exists in the `env` registry `iac_config` creates entity `config_param` with ID `<env>:config_param:<KEY>` and the same `uses` edge.
- IDs use deterministic natural keys with upsert. Running derivation again produces the same graph.

`icg.discover` lists real cloud resources (read-only) through `gcloud` and marks entities as observed:

- `env`: required string.
- `provider`: optional string (default `gcp`).
- `project`: optional string. Resolves from the graph if omitted.
- `types`: optional `[]string`. Filters the resource kinds to discover.
- `dry_run`: optional boolean (default `false`).

## shared-resource-graph-example

```
icg.derive-consumers env="prod" workspace_id="UKAR"
# -> {env:"prod", services:3, entities:2, edges:2, skipped:1, findings:[]}
icg.discover provider="gcp" project="my-proj" env="prod" types=["secret","config_param"]
# -> {source:"gcp", env:"prod", parsed:5, new:[{id:"prod:secret:db-password", type_id:"secret"}], updated:[], unchanged:1, persisted:false}
```

## shared-resource-graph-errors

- `credentials not found` in `icg.discover`: the check runs `gcloud auth print-access-token` (user credential). If the session expired, run `gcloud auth login`. Do not run `application-default login`, because this path does not use ADC. The current error message suggests the wrong command (see `ST-0033`).
- `parsed: 0` in `icg.discover` for a type: the GCP lister does not enumerate that type. `config_param` entered support on 2026-08-01. Types such as `redis`, `bigquery_dataset`, and `vertex_endpoint` enter only via import or CAI.
- Empty `env` in either tool returns 400.
- `icg.derive-consumers` without derivation config for the workspace returns 503 `"consumer derivation not configured"`.

## shared-resource-graph-antipatterns

- Do not declare ownership manually for each service. Derivation reads existing manifests. Manual declarations kept the previous model empty.
- Do not treat `skip` as approval. It means data is missing. Read the `detail` field for the fix.
- Do not expect `icg.derive-consumers` to check cloud existence. It records only manifest declarations. Use `icg.discover` to verify live resources.
- Do not reverse the canonical order for a new `env`. Run `icg.derive-consumers`, then `icg.discover`, then `deploy_preflight`. Reversing this order makes preflight return only `skip`.
