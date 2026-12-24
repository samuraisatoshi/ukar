---
title: "config-ops - Ukar workspace configuration and worktree management"
domain: tools
tags: [config, settings, worktree, workspace, ukar-code]
related_tools: [config_get, config_list, config_reset, config_set, worktree_manage]
search_phrases:
  - read or update workspace configuration in Ukar
  - list all available ukar-code configuration keys
  - reset a configuration key to its default value in Ukar
  - create or delete a git worktree with ukar-code
  - use worktree_manage to isolate work on a separate branch
---

## config-ops

The `config_*` tools manage per-workspace Ukar settings in PostgreSQL:
- `config_get key="<key>"` returns the current value of one setting.
- `config_list` lists all settings with current and default values.
- `config_set key="<key>" value="<value>"` saves a new value.
- `config_reset key="<key>"` restores the default value.

`worktree_manage` manages git worktrees for branch isolation:
- `worktree_manage op="create" branch="<branch>" path="<dir>"` creates a worktree at `path` for `branch`.
- `worktree_manage op="remove" path="<dir>"` deletes an existing worktree.
- `worktree_manage op="list"` lists active worktrees.

Use worktrees when parallel agents edit files on different branches without conflicts.

### `repoRoot` resolution
Optional `workspace_id` and `card_id` control how `worktree_manage` resolves `repoRoot`:
- Without either parameter, it uses the process `REPO_ROOT` (legacy implicit behavior).
- With an explicit `workspace_id` or a `card_id` whose Card has `TargetWorkspaceID`, it calls `worktreeinfra.ResolveRepoRoot(ws.GitRoot, ws.Directory)`.
- When set, it uses `GitRoot` (checks existence, containment, and own git toplevel).
- Otherwise, it uses `Directory` only if `Directory` is already a git toplevel.
- Unresolved explicit `workspace_id` or `card_id` returns an error. It never falls back silently to `REPO_ROOT`.

Related tickets: `CD-WORKTREE-MANAGE-SILENT-REPO-FALLBACK`, `CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK`, `CD-WORKTREE-ANCESTOR-REPO-MISMATCH`, `CD-WORKSPACE-GITROOT-FIELD`.

## config-ops-parameters

- `config_get`: requires `key`.
- `config_list`: no required parameters. Optional `namespace` filters by prefix (for example, `oracle`, `domainmap`).
- `config_set`: requires `key` and `value`. `value` is a string. The config type sets its format.
- `config_reset`: requires `key`.
- `worktree_manage`:
  - `op` (required enum): `create|remove|list`.
  - `branch`: required when `op=create`.
  - `path`: required when `op=create|remove`.
  - `create_branch` (optional boolean, default `false`): creates the branch if missing.

## config-ops-example

```text
# List all settings
config_list
# Returns: [{key:"oracle.reindex_on_commit", value:"true", default:"true"}, ...]

# Read one setting
config_get key="oracle.reindex_on_commit"
# Returns: {key:"oracle.reindex_on_commit", value:"true", type:"bool"}

# Update a setting
config_set key="domainmap.auto_analyze" value="false"

# Reset to default
config_reset key="domainmap.auto_analyze"

# Create worktree for a feature branch
worktree_manage op="create" branch="feat/CD-1082-oracle-guides" path="../ukar-worktree-cd1082"

# List active worktrees
worktree_manage op="list"
# Returns: [{path:".", branch:"dev"}, {path:"../ukar-worktree-cd1082", branch:"feat/CD-1082-oracle-guides"}]

# Delete worktree after merge
worktree_manage op="remove" path="../ukar-worktree-cd1082"
```

## config-ops-errors

- `config_get` with a missing key returns 404 `"config key not found"`.
- `config_set` with a wrong value type (for example, `"abc"` for boolean) returns 422 `"invalid value type"`.
- `config_reset` on a key without a default returns 422 `"no default value"`.
- `worktree_manage op=create` with an existing branch and `create_branch=false` reuses that branch (no error).
- `worktree_manage op=create` with an occupied path returns 409 `"worktree path already in use"`.
- `worktree_manage op=remove` on a dirty worktree returns 422 `"worktree has uncommitted changes"`. The tool does not support forced deletion.
- Unresolved explicit `workspace_id` or `card_id` returns an explicit error, never a silent fallback.
- A missing, external, or non-toplevel `GitRoot` returns an error naming the exact cause.
- A non-toplevel `Directory` without `GitRoot` returns an error advising `workspace_update` to register `GitRoot`.
  Previously, registering a container folder without `.git` made `git` match an unrelated ancestor repository. That omitted `go.mod` and vault files.

## config-ops-antipatterns

- Do not store secrets or credentials with `config_set`. Use `workspace_set-env` with environment keys instead.
- Do not run `config_reset` before you check its impact. Some keys change auto-analyze and oracle reindexing across the session.
- Do not create worktrees inside the repository directory (`./worktrees/`). Use paths outside the main repo to avoid `kanban-gate-check.js` cwd issues.
- Do not use `worktree_manage` for sequential work. Worktrees cost disk and setup time. Use them only when parallel agents edit branches at the same time.
