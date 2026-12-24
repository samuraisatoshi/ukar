---
title: "workspace-lifecycle: workspace registration and management"
domain: governance
tags: [workspace, register, info, list, env, context, link, card-policy]
related_tools: [workspace_register, workspace_info, workspace_list, workspace_update, workspace_get-context, workspace_set-context, workspace_set-env, workspace_set-active-env, workspace_unset-env, workspace_rename, workspace_link, workspace_resolve, workspace_cloud-project-add, workspace_cloud-project-remove, workspace_delete]
search_phrases:
  - how to register a new workspace in Ukar
  - how to list all registered workspaces
  - how to set an environment variable for a workspace
  - how to link a workspace to a GCP or Azure DevOps project
  - how to get or update workspace context
  - how to resolve a workspace by directory or id
  - how to delete a workspace permanently
  - how to change the card policy of a workspace to v1 or v2
---

## workspace-lifecycle-overview

A workspace is the root organizational unit in Ukar. It groups cards, sessions, KB entries, tips, and envsets.

- `workspace_register id="MYWSP" name="..." directory="/path"` creates a new workspace. Valid `workspaceType` values are `standalone`, `orchestrator`, and `component`.
- `directory` is the broad discovery prefix (`FindByDirectoryPrefix`).
- Optional `gitRoot` (in register and update) is the exact git checkout used by worktree and dispatch when `directory` contains sibling checkouts. The server checks that `gitRoot` exists, lies inside `directory`, and is its own `git rev-parse --show-toplevel` (`CD-WORKSPACE-GITROOT-FIELD`).
- Optional `vaultRel` is the vault path relative to `directory` (default `"obsidian-vault"`). It is independent of `gitRoot` and never changes git resolution (`CD-WORKSPACE-VAULTREL-FIELD`).
- `workspace_info id="MYWSP"` or `directory="/path"` returns full metadata, including `gitRoot` and `vaultRel`.
- `workspace_list` lists all workspaces and accepts an optional `status` filter.
- `workspace_update id="MYWSP"` updates metadata (`addTech`, `removeTech`, `gitRoot`, `vaultRel`) and `status` (`active|archived`). Status changes archive or reactivate the workspace (`CD-WORKSPACE-ARCHIVE-WIRING`).
- `workspace_get-context workspace_id="MYWSP"` returns the KV context blob. `workspace_set-context workspace_id="MYWSP" context={key:value}` saves it.
- `workspace_set-env id="MYWSP" key="K" value="V"` saves an environment variable. `workspace_set-active-env id="MYWSP" env="prd"` sets the active environment.
- `workspace_link` links workspaces together. `workspace_resolve` resolves a workspace by cwd or id.
- `workspace_cloud-project-add` and `workspace_cloud-project-remove` manage linked cloud projects.

## workspace-lifecycle-parameters

- `workspace_register`: Requires `id`, `name`, and `directory`. `workspaceType` defaults to `standalone`. Optional `gitRoot` and `vaultRel` pass validation before saving. The server never ignores them silently.
- `workspace_info`: Pass `id` or `directory` to look up one workspace. Omit both to return all workspaces.
- `workspace_list`: Optional `status` (`active` or `archived`).
- `workspace_update id="MYWSP"`: Requires `id`. `addTech` and `removeTech` update the tech list. `gitRoot` and `vaultRel` use the same validation as `workspace_register`. `status` (`active|archived`) calls `Archive` or `Activate`. Any other value returns `400`. Optional `card_policy` (`v1|v2`; see `workspace-card-policy`) updates the card policy. Omitting it leaves the policy unchanged.
- `workspace_set-env id="MYWSP" key="K" value="V"`: Requires `id`, `key`, and `value`.
- `workspace_set-active-env id="MYWSP" env="hml"`: Requires `id` and `env`.
- `workspace_set-context workspace_id="MYWSP" context={...}`: `context` is an optional KV map. Omitting it clears the blob.
- `workspace_cloud-project-add id="MYWSP" project_id="GCP_PROJECT"`: Links a cloud project to the workspace.

## workspace-lifecycle-example

```text
# Register a new workspace
workspace_register id="acme-api" name="Acme API Service" directory="/path/to/acme-api" workspaceType="standalone" primaryLanguage="python"

# List and inspect info
workspace_list
workspace_info id="acme-api"

# Set env vars and active env
workspace_set-env id="acme-api" key="GOOGLE_CLOUD_PROJECT" value="my-project-id"
workspace_set-active-env id="acme-api" env="dev"

# KV context
workspace_set-context workspace_id="acme-api" context={"sprint":"SP-001","focus":"ingest-pipeline"}
workspace_get-context workspace_id="acme-api"

# Link cloud project
workspace_cloud-project-add id="acme-api" project_id="gcp-acme-api-prod"

# Archive a duplicate workspace (recommended default; reversible with status="active")
workspace_update id="acme-api-DUP" status="archived"

# Delete permanently (irreversible) - blocked by default if dependents exist
workspace_delete id="acme-api-DUP" confirm=true
# If blocked by dependents and orphaning is acceptable:
workspace_delete id="acme-api-DUP" confirm=true force=true
```

## workspace-lifecycle-errors

- `workspace_register` without `id`: `400`. Duplicate `id`: `409`. Missing `directory`: `422`. Invalid `workspaceType`: `422` `"invalid workspace type"`.
- Invalid `gitRoot` (missing, outside `directory`, or not its own git toplevel): `400` with exact cause.
- Absolute `vaultRel` or `vaultRel` containing `".."`: `400`.
- `workspace_info` or `workspace_update` with non-existent `id`: `404`.
- `workspace_update` with `status` outside `active`/`archived`: `400` listing accepted values.
- `workspace_update` with `card_policy` outside `v1`/`v2`, empty, or non-string: `400` listing accepted values. The server applies nothing from that call.
- `Archive` or `Activate` when the workspace already has that status: error (`"workspace is already archived/active"`).
- `workspace_set-env` without `key` or `value`: `400`.
- `workspace_set-active-env` with unknown env: `422`.
- `workspace_cloud-project-add` with an already linked project: `409`.
- `workspace_delete` without `confirm=true`: `400` `"confirm must be true to delete a workspace — this is irreversible"` (regardless of `force`).
- `workspace_delete` with non-existent `id`: `404`.
- `workspace_delete` with dependents and without `force`: `409` with `dependents: {category: count}`.

## workspace-lifecycle-antipatterns

- Do not register a workspace without `directory` pointing to the real repo directory. Binding by cwd depends on it.
- Do not store secrets in `workspace_set-context`. Use envsets instead.
- Do not set `workspaceType="orchestrator"` without linked component workspaces.
- Do not use an unfiltered `workspace_list` as a proxy for the active workspace. Use `workspace_get-context` or session binding.
- Archive duplicate or mistaken workspaces with `workspace_update id="..." status="archived"` by default. It is reversible.
- Use `workspace_delete` (`CD-WORKSPACE-DELETE`) only when you are sure you never need the record again. See `workspace-delete-antipatterns` for `force=true` risks.

## workspace-card-policy
Each workspace has a card policy: `v1` or `v2`. It sets the card rule version that the workspace uses.
`v1` keeps the previous format. A workspace on `v1` behaves the same as before the card shape check. Existing workspaces start on `v1`.
`v2` enables the card shape check and the shape rule in grooming steps. `workspace_register` sets new workspaces to `v2`. A repeat registration keeps the stored value.
Change the value with `workspace_update id="MYWSP" card_policy="v2"` or `card_policy="v1"`. Omitting `card_policy` changes nothing. Any other value, including an empty string, returns HTTP `400` with the allowed values and applies nothing.
`workspace_info` returns the value in `Metadata.card_policy`. A missing key means `v1`. Changes apply to the next call without a restart. The change does not stop cards already in `ready` or `doing`.

## workspace-delete

`workspace_delete id="MYWSP" confirm=true` deletes a workspace record permanently. It is irreversible. Use `workspace_update status="archived"` as the default.

`workspace_delete` always requires `confirm=true`, even with `force=true`. By default (`force` absent or `false`), delete blocks when real dependents exist:
- `kb_epics`, `kb_sprints`, and `kb_cards` (owner `workspace_id`, not `target_workspace_id`, which is `SET NULL`-safe).
- `card_tasks`, `workspace_kb`, `workspace_tips`, `workspace_envs`, and `workspace_cloud_projects`.
- `workspace_deps` (as source or target), `side_tasks`, `roadmap_items`, and child workspaces (`parent_id`).

Cache, telemetry, and session tables do not block delete because the system can rebuild them:
`embeddings`, `rag_search_episodes`, `oracle_misses`, `dm_*`, `agent_presence`, `agent_environments`, `ctx_sessions`, `ctx_notes`, `ctx_todos`, `tool_execution_errors`, and `domainmap_job_timestamps`.

The dependent count check and delete run in the same Postgres transaction. That prevents race conditions between checking and deleting.

`force=true` bypasses the dependent check and deletes the workspace anyway. Dependents do not cascade-delete; they become orphans pointing to a missing `workspace_id`. Only tables with real foreign keys behave differently:
- `ON DELETE CASCADE`: `workspace_deps`, `workspace_envs`, `workspace_cloud_projects`.
- `ON DELETE SET NULL`: `ctx_sessions.git_workspace_id`, `kb_cards.target_workspace_id`.

## workspace-delete-parameters

- `id`: Required workspace ID to delete.
- `confirm`: Required boolean with no default. Omitting it or passing `false` blocks before the server checks dependents.
- `force`: Optional boolean, default `false`. It bypasses only the dependent check, never `confirm`.

## workspace-delete-example

```text
# Blocked by default if dependents exist (returns 409 + counts)
workspace_delete id="WS-DUP-ANALYSIS" confirm=true
Output: 409 {"error": "workspace has dependents (kb_cards=3, kb_epics=1) — use force=true to delete anyway (...)", "dependents": {"kb_cards": 3, "kb_epics": 1}}

# force=true accepts orphaning and deletes anyway
workspace_delete id="WS-DUP-ANALYSIS" confirm=true force=true
Output: 200 {"deleted": true, "id": "WS-DUP-ANALYSIS"}
```

## workspace-delete-errors

- Missing `id`: `400`.
- Missing or `false` `confirm`: `400` `"confirm must be true to delete a workspace — this is irreversible"`. The server checks this before any dependent query or delete.
- Non-existent `id`: `404`.
- Dependents exist without `force=true`: `409` with `{error, dependents: {category: count}}`. Deletes zero rows.

## workspace-delete-antipatterns

- Do not pass `force=true` before you read the `409` response and check every orphaned category and count. There is no cascade delete and no undo.
- Do not use `workspace_delete` first for duplicate or obsolete workspaces. Use `workspace_update status="archived"` instead.
- Do not treat the `409` `dependents` map as a full reference list. It counts only user work tables, not cache or telemetry tables.

## workspace-unset-env

`workspace_unset-env id="MYWSP" key="K"` deletes an environment variable set by `workspace_set-env`. Use it to clean obsolete keys, delete rotated credentials, or revert settings without saving an empty value. The change takes effect immediately in the active envset.

## workspace-unset-env-parameters

Requires `id` (workspace ID) and `key` (exact variable name). It accepts no `env` parameter and deletes from the base workspace layer. To change a specific envset, activate that envset context and use `workspace_set-env`.

## workspace-unset-env-example

```text
# Delete obsolete environment variable
workspace_unset-env id="UKAR" key="LEGACY_API_TOKEN"
Output: {removed: true, key: "LEGACY_API_TOKEN"}

# Confirm deletion
workspace_info id="UKAR"
# env_vars no longer contains "LEGACY_API_TOKEN"
```

## workspace-unset-env-errors

- Non-existent `key`: `404` `"env key not found"`.
- Non-existent workspace `id`: `404`.
- Empty `key`: `400`.

## workspace-unset-env-antipatterns

- Do not call `workspace_set-env key="K" value=""` to delete a variable. An empty value keeps the key in storage and breaks existence checks.
- Do not delete production environment variables before you confirm no active service needs them.

## workspace-rename

`workspace_rename id="MYWSP" name="New Name"` changes the display name of a workspace without changing its `id`. The `id` stays immutable after registration. Use this tool to fix typos or reflect a project scope change.

## workspace-rename-parameters

Requires `id` (immutable workspace ID) and `name` (new display name). To change an `id`, register a new workspace and migrate data.

## workspace-rename-example

```text
# Rename workspace after scope change
workspace_rename id="acme-api" name="Acme Core API Service"
Output: {id: "acme-api", name: "Acme Core API Service", updated_at: "..."}

# Confirm update
workspace_info id="acme-api"
# name: "Acme Core API Service"
```

## workspace-rename-errors

- Non-existent `id`: `404`.
- Empty `name`: `400` `"name required"`.
- Duplicate `name`: `409` `"name already in use"`.

## workspace-rename-antipatterns

- Do not expect `workspace_rename` to change `id`. All cards, sessions, and KB entries reference the immutable `id`.
- Do not use `workspace_rename` to version a workspace. Register a new workspace with `workspace_register` when scope changes substantially.

## workspace-lifecycle-group-filesystem

Filesystem tools (`file_*`, `data_csv`, `data_*`, `gradle_*`) resolve paths against the request workspace group from header `X-Ukar-Workspace`. A group equals the orchestrator workspace plus all its components (`workspaceType` orchestrator/component and `ParentWorkspaceID`, using `WorkspaceRepository.FindGroupMembers`).

The request workspace directory comes first as the anchor for relative paths. An absolute path passes if it lies inside any root of the group. A component can read or write a sibling component file with an absolute path. You need no extra parameter. Paths outside all group roots fail.

The group is the security boundary, never global access. This relaxes per-workspace isolation (`EP-122`) only within the group. A `standalone` workspace is a group of one. Workspaces from other groups remain inaccessible.

`pathsafe.ConfineToGroup` enforces confinement with `filepath.Rel` and handles `..` after `Clean`. Resolution is lexical and does not follow symlinks. `vault_*` and `handoff_*` use single Ukar stores (`VAULT_BASE_PATH` and `HANDOFF_BASE_PATH`). They keep single-base behavior with the same strict confinement.

## workspace-lifecycle-group-orchestration

The same group model (`workspaceType`, `ParentWorkspaceID`, and `WorkspaceAuthService.IsAuthorized`) controls cross-workspace orchestration. The actor rule permits `requestor -> target` if and only if:
- `requestor == target` (self),
- `target.ParentWorkspaceID == requestor` (orchestrator to its component), or
- a workspace dependency link connects `requestor` to `target`.

Otherwise, the server denies access. Siblings do not authorize each other (`C1` cannot access `C2`). A component does not access its orchestrator without a link. Workspaces from other groups always fail.

### Cross-workspace kanban writes
An orchestrator agent operates a component board by sending the component `workspace_id` in the write body (`kanban_card-move`, `card-assign`, `card-assign-sprint`, `card-create`, `card-update`). The actor is the session workspace (`X-Ukar-Workspace` header). The target is the body `workspace_id` (or the header when absent). Unauthorized cross-workspace calls return `403`.

Under Model A, only the actor crosses workspaces. Each resource stays scoped to its workspace by composite primary key `(id, workspace_id)`. Assigning a card to a sprint from another workspace still fails with a contextual error naming the workspace.

### Dispatch and worktree in a component
`cardtask.dispatch` accepts an optional target `workspace_id` that defaults to the session workspace. When target differs from actor, `IsAuthorized` checks group permission and returns `403` outside the group. The server creates the worktree and env from the target component `directory`, not the orchestrator directory. The harness layer handles spawning the teammate inside the worktree cwd.

### Component perspective
Your orchestrator (using `ParentWorkspaceID`) can manage cards on your board, create worktrees in your repo, and read or write group files. Expect this behavior inside the group boundary. No external workspace can access your board, repo, or files. A `standalone` workspace has no orchestrator and preserves `EP-122` isolation.

### Teammate A2A identity
A teammate inside a component worktree resolves `X-Ukar-Workspace` to that component by cwd (`CD-689`). Its announce and IAM calls register in the component roster. The data model supports `kind=spawned` per `(workspace, alias)` (`EP-120`). `CD-A2A-SUBAGENT-IDENTITY` tracks live A2A identity for harness subagents.

### Uniform boundary
The same group rule governs filesystem access, kanban writes, dispatch, and shared deploy governance (`deploy-shared-governance`, `EP-117`). Only the actor crosses workspaces; resources stay inside their own workspace. Calls outside the group return `403`.
