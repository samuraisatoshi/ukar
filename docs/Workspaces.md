# Workspaces — register and bind projects

A **workspace** is the isolation unit in Ukar.
Each workspace has its own kanban board, RAG index, KB/tips, and optional Azure DevOps settings.
One `ukar-core` instance serves many workspaces at the same time.
This document explains how to register a workspace and how a session binds to a workspace.

## Workspace types

```
WorkspaceType = standalone | orchestrator | component
```

- **standalone**: Default type. Represents one project with no hierarchy.
- **orchestrator**: Parent workspace for a multi-repo group. It coordinates several component repositories.
- **component**: Belongs to exactly one orchestrator through `ParentWorkspaceID`. The parent workspace must exist and have type `orchestrator`. `workspace_register` and `workspace_update` check this rule and reject invalid inputs (`CD-WORKSPACE-COMPONENT-PARENT-FIELD`).

## Register a workspace

```
workspace_register {
  id: "my-project",
  name: "my-project",
  directory: "/absolute/path/to/the/checkout",
  workspaceType: "standalone"            # optional, defaults to standalone
}
```

For a **component**, add `parentWorkspaceId` and point it to a registered `orchestrator` workspace:

```
workspace_register {
  id: "my-component",
  name: "my-component",
  directory: "/absolute/path/to/the/component/checkout",
  workspaceType: "component",
  parentWorkspaceId: "my-orchestrator"
}
```

If you omit `parentWorkspaceId` when `workspaceType` is `"component"`, the API returns HTTP `400`.
The error message is `"component workspace requires a parent workspace id"`.
`CD-WORKSPACE-COMPONENT-PARENT-FIELD` added this required field.
`workspace_update` accepts the same fields to update a workspace later.
Both tools check that the parent exists and has type `orchestrator`.
Both tools reject a workspace that names itself as parent.

### Link a component to its orchestrator

```
workspace_link { action: "add", sourceId: "my-orchestrator", targetId: "my-component", depType: "component" }
```

This call creates a dependency edge from `orchestrator` to `component`.
Group-scoped governance and deploy features use this edge.
If the component has an empty `ParentWorkspaceID`, this call also sets it.
This call never overwrites an existing parent.
Use `workspace_register` or `workspace_update` to change an existing parent.

## What Ukar does not do

- **Ukar does not create the Azure DevOps git repository.** No MCP tool creates repositories today. Create the repository first:
  ```sh
  az repos create --organization https://dev.azure.com/<org> --project <project> --name <repo-name>
  ```
  Clone the repository, then run `workspace_register` with the local path.
- **Ukar does not clone or create component repositories** for an orchestrator group. Create your own directory layout with `git clone`.

## Session workspace binding

`CD-MCP-HARDCODED-WORKSPACE-ENV` fixed the old hardcoded workspace bug.
See [/Install](/Install) (section "Workspace resolution") for full details.

- By default, each session resolves its workspace from the directory where you start `claude` or `opencode`. It calls `workspace.resolve-path` against registered `directory` values. It does not use a fixed install-time value.
- To override this for one session, run `export UKAR_WORKSPACE_ID=<id>` in the shell before you start `claude` or `opencode`.
- The MCP server subprocess reads `UKAR_WORKSPACE_ID` once at startup. Setting it inside an active session has no effect. Setting it after startup has no effect.
- The resolved workspace is the **actor** in every cross-workspace write check. This applies to `kanban.card-create` and other `kanban.card-*` write tools.
- Writes to a different `workspace_id` fail with HTTP `403`: `"workspace X is not authorized to operate on workspace Y"`.
- An explicit `workspace_link` or `parentWorkspaceId` relationship authorizes cross-workspace writes (`CD-ORCHOPS-A1`).
- This `403` error checks the bound identity of the session, not only the `workspace_id` in the request body.

## Checklist for a new workspace

1. Check that your session `cwd` matches the registered `directory`. Or check that you ran `export UKAR_WORKSPACE_ID=<id>` in the shell before starting `claude` or `opencode`.
2. For cross-workspace writes (for example, an orchestrator managing a component), check that a `workspace_link` or `parentWorkspaceId` connects both workspaces. A `403` error means no authorization link exists.
3. Do not run `export UKAR_WORKSPACE_ID=...` inside an active session. Close the session, open a new terminal, export the variable, and start a new session.

## Export and import workspaces

Use Tipiti archives and zero-extract NFSv3 streaming to move a workspace between computers without writing uncompressed database dumps to disk:

```bash
ukar-cli workspace export --workspace my-project --out /path/to/exports/my-project.tipiti
ukar-cli workspace import --archive /path/to/exports/my-project.tipiti --target-dir /path/to/target/my-project
```

For an `orchestrator` with `component` workspaces, export each `workspace_id` separately and import the parent `orchestrator` first.
See [Workspace-Portability](/Workspace-Portability) for compression profiles, encryption, MCP/HTTP usage, and error codes.
