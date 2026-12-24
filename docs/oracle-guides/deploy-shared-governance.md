---
title: "deploy-shared-governance - shared deployment governance (orchestrator vs. components)"
domain: governance
tags: [deploy, governance, ownership, orchestrator, component, consumer, platform, ukar-infra, ep-117, write-delegation]
related_tools: [deploy_manifest-save, deploy_manifest-who-owns, deploy_manifest-owned-by, deploy_manifest-consumed-by, deploy_manifest-add-consumer, deploy_manifest-transfer-owner, deploy_manifest-consumer-parity, deploy_manifest-set-write-delegation, workspace_link]
search_phrases:
  - how shared deployment governance works in Ukar
  - shared config lives in the orchestrator while components manage their own entries
  - who owns and who consumes a deploy config
  - why deploy_manifest-save returned 403 forbidden not owner
  - platform_owned shared config belongs to the orchestrator
  - automatic config promotion when a workspace becomes a component
  - how to let another workspace write a manifest without transferring ownership
  - cross-workspace write delegation approved by a human user (Decision D)
---

## deploy-shared-governance

In multi-repo projects, Ukar separates two workspace roles: `orchestrator` and `component` (`workspace_type`: `orchestrator`, `component`, or `standalone`). A component points to its orchestrator through `parent_workspace_id`.

Shared deployment config (IaC and manifests) lives at the orchestrator scope for governance and parity. The responsible component agent authors and manages its own entries. This prevents the orchestrator agent from becoming a bottleneck.

Each shared config carries ownership markers (EP-117):
- `owner_workspace_id`: the single owner workspace with write authority. For `platform_owned` config, the owner is the orchestrator.
- `consumers`: dependent workspaces. The list can include the owner.
- `platform_owned`: config shared by all components without a natural owner (such as a shared VPC or GCP project). The orchestrator owns it.
- `delegated_writers` (Decision D, 2026-08-29): non-owner workspaces granted write access by explicit human approval via `deploy_manifest-set-write-delegation`.

Governance scope resolves per request. A component resolves to `parent_workspace_id`. Standalone and orchestrator workspaces resolve to themselves. A component calling `deploy_manifest-save` writes inside the orchestrator scope with `owner` set to the component.

## deploy-shared-governance-parameters

### Manifest markers (inside `manifest` on `deploy_manifest-save`)
- `owner_workspace_id` (string): owner workspace. Auto-assigned to the caller on creation when omitted.
- `consumers` (`[]string`): dependent workspaces.
- `platform_owned` (bool): `true` marks platform-shared config. Both caller and owner must be the orchestrator.
- `delegated_writers` (`[]string`, Decision D): non-owner workspaces with human-approved write access. `deploy_manifest-save` clears this field if supplied. Only `deploy_manifest-set-write-delegation` writes it. Delegations never expire automatically; revoke them with `grant:false` and audit via `who-owns`.

### Helper tools
- `deploy_manifest-who-owns` `{service, env}`: returns `owner`, `consumers`, `platform_owned`, and `delegated_writers`.
- `deploy_manifest-owned-by` `{workspace?, env?}`: returns manifests owned by `workspace` (defaults to caller).
- `deploy_manifest-consumed-by` `{workspace?, env?}`: returns manifests consumed by `workspace`.
- `deploy_manifest-add-consumer` `{service, env, consumer}`: adds a consumer (owner only).
- `deploy_manifest-transfer-owner` `{service, env, new_owner}`: transfers ownership permanently (owner only).
- `deploy_manifest-consumer-parity` `{}`: checks cross-component owner collisions and drift affecting consumers.
- `deploy_manifest-set-write-delegation` `{service, env, delegate_workspace_id, justification, by_human, grant?}`: grants (`grant` omitted or `true`) or revokes (`grant:false`) write access for a non-owner workspace. Returns 422 on `platform_owned` manifests.

### Authority rules (hard block)
- **Write:** owner only. Only the orchestrator writes `platform_owned` config. The first writer adopts legacy ownerless config.
- **Only exception:** workspaces in `delegated_writers` can read and write. Unlike `transfer-owner`, delegation is additive and revocable, and the owner keeps write access.
- **Read:** owner, consumers, orchestrator, and delegated writers. Everyone can read `platform_owned` and legacy config.

`deploy_manifest-set-write-delegation` requires `by_human:true`. An agent must never grant delegation without explicit human confirmation. Required `justification`, granting workspace, and timestamp go into `delegation_audit`. Revocation sets `revoked_at` and never deletes the audit entry. `delegate_workspace_id` must exist as a registered workspace (otherwise 404).

## deploy-shared-governance-example

Scenario: orchestrator `SYSTEM` with components `acme-api` and `acme-web`.

1. Link the component to the orchestrator (promotes component configs into orchestrator scope):
   `workspace_link {action:"add", sourceId:"SYSTEM", targetId:"acme-api", depType:"component"}`

2. `acme-api` saves its manifest (writes to orchestrator scope with owner `acme-api`):
   `deploy_manifest-save {manifest:{service:"core-api", env:"prod", workload_type:"cloud-run", owner_workspace_id:"acme-api", consumers:["acme-web"]}}`

3. Orchestrator `SYSTEM` creates shared platform config (VPC):
   `deploy_manifest-save {manifest:{service:"shared-vpc", env:"prod", platform_owned:true}}`

4. Discover ownership:
   - `deploy_manifest-who-owns {service:"core-api", env:"prod"}` returns owner `acme-api`, consumers `["acme-web"]`.
   - `deploy_manifest-owned-by {workspace:"acme-api"}` returns `core-api`.
   - `deploy_manifest-consumed-by {workspace:"acme-web"}` returns `core-api` and `shared-vpc`.

5. `acme-web` cannot add itself as consumer on another owner's config. Only the owner calls `add-consumer`.

6. Delegate temporary write access (Decision D) with explicit human approval:
   `deploy_manifest-set-write-delegation {service:"core-api", env:"prod", delegate_workspace_id:"acme-ops", justification:"acme-api unavailable, urgent OLLAMA_HOST fix", by_human:true}`
   `acme-ops` can now call `deploy_manifest-add-env-var` on `core-api`/`prod`. `deploy_manifest-who-owns` still reports owner `acme-api`.

7. Revoke delegation when work finishes:
   `deploy_manifest-set-write-delegation {service:"core-api", env:"prod", delegate_workspace_id:"acme-ops", justification:"fix complete", by_human:true, grant:false}`
   Writes from `acme-ops` now return 403 again.

## deploy-shared-governance-errors

- **403 `"only the owner ... may write this config"`:** caller is neither owner nor delegated writer. Ask the owner, transfer ownership, or request human-approved delegation.
- **403 `"platform-owned config: only the orchestrator ... may write"`:** only the orchestrator writes `platform_owned` config.
- **403 `"workspace ... is not an owner or consumer"`:** read denied. Ask the owner to run `add-consumer`.
- **422 `"owner_workspace_id is required"`:** every shared config requires an owner.
- **422 `"platform-owned config must be owned by the orchestrator"`:** `platform_owned=true` requires orchestrator ownership.
- **400 `"service, delegate_workspace_id, and justification are required"`:** pass all three fields even to revoke delegation.
- **400 `"cross-workspace write delegation requires explicit human approval (by_human=true)"`:** call omitted `by_human:true`.
- **404 `"delegate workspace not found"`:** `delegate_workspace_id` does not exist. Check IDs with `workspace_list`.

## deploy-shared-governance-antipatterns

- Do not have the orchestrator agent author component-specific config. The component owns its details; the orchestrator owns only `platform_owned` config.
- Do not reuse service names across components under one orchestrator. Config keys use `(scope, service, env)`. `consumer-parity` flags owner collisions without merging.
- Do not hand-type another workspace as `owner_workspace_id` on creation. The API blocks it with 403.
- Do not ignore drift that affects consumers. Resolve `consumer-parity` findings before deploy.
- Do not use `set-write-delegation` as a permanent replacement for `transfer-owner`. Unrevoked delegations become un-audited ownership.
- Do not self-delegate or infer `by_human:true` from earlier approvals. Obtain explicit human confirmation for each call.
