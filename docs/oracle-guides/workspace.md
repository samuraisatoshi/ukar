title: workspace domain guide
namespace: oracle
tags: [workspace, set-context, get-context, resolve, register, warmup, kanban-precondition]
domain: governance
search_phrases:
  - workspace set-context get-context resolve register X-Ukar-Workspace proxy cwd
  - workspace binding cwd session kanban scoping workspaceId header
  - workspace cloud project add unlink active env register directory

## workspace
Every Ukar kanban operation requires a workspace context. A workspace scopes cards, sprints, epics, tasks, and gates.

The `CD-689` proxy reads the session `cwd` and injects the `X-Ukar-Workspace` header. `ukar-core` uses that header to scope each call. Some tools, such as `card-list`, also accept `workspace_id` in the body. Other tools, such as `cardtask.list`, read only the `X-Ukar-Workspace` header.

Wrong workspaces cause empty results or writes to the wrong workspace. Workspace IDs are case-sensitive. For example, `"UKAR"` differs from `"ukar"`.

The `workspace_*` tools manage metadata and stored context blobs. They are `workspace_set-context`, `workspace_get-context`, `workspace_list`, `workspace_resolve`, `workspace_register`, and `workspace_info`. These tools do not bind the session. The proxy binds the session from `cwd`.

Under `EP-117`, `workspaceType` accepts `standalone`, `orchestrator`, or `component`. A `component` workspace sets `parent_workspace_id`. `governanceScope(ws)` returns the parent ID for a component workspace. Otherwise, `governanceScope(ws)` returns the workspace ID itself. Shared deploy configs stay in the orchestrator scope.

Run `workspace_link {action:add, sourceId:ORCH, targetId:COMP, depType:component}` to link a component to an orchestrator. This command promotes component manifests to the orchestrator scope (`owner=component`). See `deploy-shared-governance`.

## workspace-set-context
`workspace_set-context` writes a key-value context blob on a workspace. It does not activate a session.

- Required: `workspace_id` (string, maps to `id`).
- Optional: `context` (open key-value record).

`handleSetContext` checks `id`. Without `id`, it returns `400` `"id is required"`. On success, it writes the blob with `svc.SetContext` and returns `true`.

Example: `workspace_set-context workspace_id="UKAR" context={"lastCard":"CD-123"}`.

Use this tool to save state across sessions. Do not use it to switch the current workspace. The `CD-689` proxy reads the effective workspace from `cwd`.

## workspace-get-context
`workspace_get-context` reads the key-value context blob that `workspace_set-context` saves.

- Required: `workspace_id` (string, maps to `id`).

Without `id`, `handleGetContext` returns `400` `"id is required"`. On success, it returns the blob from `svc.GetContext`.

This tool does not return the active session workspace. It has no session concept. Run `workspace_info` with `id` or `directory` to check metadata or the active workspace.

Example: `workspace_get-context workspace_id="UKAR"`.

## workspace-list
`workspace_list` returns all registered workspaces. It accepts an optional `status` string filter. The proxy serves it over HTTP `GET`.

Use `workspace_list` when you do not know the exact `workspaceId` or a name. When the user gives a name, partial ID, or alias, use `workspace_resolve`.

Use the output to select the correct `id` for tools that require `workspace_id`. The output also confirms that `workspace_register` saved a workspace.

## workspace-resolve
`workspace_resolve` maps a keyword to a canonical `workspace_id`. It accepts a `q` string: a name, partial ID, or alias. The proxy serves it over HTTP `GET`.

Use `workspace_resolve` when the user names the workspace. It handles case differences and name variations in one call.

Example: `workspace_resolve q="Ukar"`.

Send the returned ID to kanban tools. Also check that `cwd` matches the target workspace. If no match returns, run `workspace_list` before you ask the user.

## workspace-register
`workspace_register` creates a new workspace.

- Required: `id` (string), `name` (string), and `directory` (string for `cwd` binding).
- Optional: `description`, `primaryLanguage`, `workspaceType` (`standalone`, `orchestrator`, `component`), `adoOrg`, `adoProject`, and `adoRepoId`.

The tool does not accept `cwd` or `gitRemote`. Use `directory` for binding. Use `ado*` fields for repository coordinates.

Registration creates the card-ID sequence in `workspace_sequences`. It derives the prefix from `name` with `derivePrefix`. It uses `ON CONFLICT DO NOTHING`. Repeat calls are idempotent (`CD-632`).

After registration, `workspace_list` and `workspace_resolve` return the workspace. When a session runs in `directory`, the proxy injects `X-Ukar-Workspace`.

## workspace-warmup-sequence
Run this sequence at session start before any kanban action. It checks the effective workspace.

1. Check that the session runs in the target `directory`. The `CD-689` proxy reads `X-Ukar-Workspace` from `cwd`.
2. Run `workspace_info id="<id>"` or `workspace_info directory="<cwd>"` to check which workspace responds.
3. Run `workspace_resolve q="<name>"` when the user gives a project name.
4. For projects other than `UKAR`, check the ID before you create cards.

Use `workspace_get-context` and `workspace_set-context` only for stored context blobs. Do not use them to switch workspaces. Missing this check causes most wrong-workspace bugs.

## errors-workspace
Workspace errors come from missing context, wrong IDs, or the wrong `cwd`.

- Without `workspace_id`, `workspace_set-context` and `workspace_get-context` return `400` `"id is required"`.
- Missing cards mean the proxy used the wrong `cwd`. Or the tool reads only `X-Ukar-Workspace`, such as `cardtask.list`. Run in the correct `directory` or send the correct header.
- Empty `workspace_resolve` results mean wrong case or unknown names. IDs are case-sensitive (`"UKAR"` differs from `"ukar"`). Run `workspace_list` to read valid IDs.
- Wrong `cwd` or headers save artifacts in the wrong workspace. Run `kanban_workspace-reassign` to move them.

## workspace-cloud-project-add
`workspace_cloud-project_add` links a cloud project ID to an Ukar workspace.

- Required: `workspaceId` (string), `projectId` (string), `provider` (`gcp | aws | azure`), and `env` (`shared.Env`: `dev`, `qa`, `hml`, `staging`, `prod`, or custom non-empty string).
- Optional: `isDefault` (bool) sets the project as default for that `env`.

The tool returns the updated workspace with the new entry. Missing required fields return `400` `"workspaceId, projectId, provider, and env are required"`.

Fix note (`CD-1033`, `2026-07-10`): old `ukar-workspace.js` bundles sent `workspace.cloud-project.add` with a dot. That returned `405`. Rebuild the bundle and restart Claude Code to apply the fix.

Example: `workspace_cloud-project_add workspaceId="acme-api" projectId="acme-prod-gcp" provider="gcp" env="prod" isDefault=true`.

## workspace-cloud-project-remove
`workspace_cloud-project_remove` unlinks a cloud project from a workspace.

- Required: `workspaceId` (string), `projectId` (string), and `env` (string).

It returns `{"removed": true}` if it unlinks an entry. Otherwise, it returns `{"removed": false}` (idempotent). Missing fields return `400` `"workspaceId, projectId, and env are required"`.

The same `CD-1033` path defect hit this tool. The same `2026-07-10` fix corrected it.

Example: `workspace_cloud-project_remove workspaceId="acme-api" projectId="acme-prod-gcp" env="prod"`.

## workspace-info
`workspace_info` returns full workspace metadata. Send `id` (string) or `directory` (string). Without both, it returns `400` `"id or directory is required"`.

The response contains `id`, `name`, `directory`, `status`, `primaryLanguage`, `repoType`, `techStack`, `cloudProjects`, `activeEnv`, and ADO coordinates.

Run `workspace_info directory=<cwd>` to check the session workspace. Run `workspace_info id="acme-api"` to check `cloudProjects` and `activeEnv` before `workspace_cloud-project_add`. Unlike `workspace_get-context`, this tool returns metadata, not the context blob. Missing workspaces return `404`.

Example: `workspace_info directory="/Users/alice/Documents/DevLabs/typescript/acme-api"`.

Directory lookup uses longest prefix match (`CD-WORKSPACE-INFO-WORKTREE-PREFIX-MATCH`, `2026-09-05`). `GetInfo` calls `FindByDirectoryPrefix`, not exact `FindByDirectory`. Git worktrees (`.../repo/.ukar/worktrees/CD-X/...`) are mandatory since `2026-08-28`. Now a `cwd` in a worktree maps to its owning workspace instead of `404`.

Before this fix, `kanban.require-active-cardtask` blocked Edit/Write in worktrees with `"no card in doing"`. It blocked writes even with an active card task. Exact directory matches still work as the longest prefix.

Exception: workspace discovery (`migrate_workspaces.go` and `upsertWorkspace`) still uses exact `FindByDirectory`. It checks if that exact directory exists, not if it sits in another workspace.

## workspace-set-active-env
`workspace_set-active-env` sets the active environment of a workspace for deploy and IaC operations.

- Required: `id` (string) and `env` (`shared.Env`: `dev`, `qa`, `hml`, `staging`, `prod`, or custom non-empty string).

On success, it returns `true`. Missing fields return `400` `"id and env are required"`. Missing workspaces return `404`.

The database stores `activeEnv`, and `workspace_info` returns it. After you set `activeEnv`, run `iac_config-manage action="preflight" env=<activeEnv>` to check configs before deploy.

Example: `workspace_set-active-env id="acme-api" env="prod"`.

## workspace-portability
Use `workspace_export` and `workspace_import` (or `ukar-cli workspace export|import`) to migrate a workspace between computers with Tipiti compression and zero-extract NFSv3 streaming. See the `workspace-portability` Oracle guide and `docs/Workspace-Portability.md` for parameters, examples, orchestrator/component ordering, and error codes.
