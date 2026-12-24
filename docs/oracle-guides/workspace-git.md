---
title: "workspace-git - git context and path resolution in Ukar"
domain: tools
tags: [workspace, git, context, branch, path, resolve, ukar-code]
related_tools: [workspace_get-git-context, workspace_resolve-path, workspace_set-git-context]
search_phrases:
  - how to get workspace git context in Ukar
  - how to resolve a relative workspace path in Ukar
  - how to bind a git branch to a workspace in Ukar
  - workspace git context branch resolve-path set-git-context
  - how to check the active branch in an Ukar workspace
---

## workspace-git

These `ukar-code` tools manage git context and path resolution:
- `workspace_get-git-context workspaceId="W"` returns the current git context for the workspace. It includes branch, remote, HEAD commit, and staged or unstaged files.
- `workspace_resolve-path workspaceId="W" path="<relative>"` converts a relative path inside the workspace into an absolute filesystem path. It keeps file references portable across environments.
- `workspace_set-git-context workspaceId="W"` binds a branch and repository to the current session workspace. Use it so code operations run on the correct branch.

## workspace-git-parameters

- `workspace_get-git-context`: Requires `workspaceId`. Returns `{branch, remote, commit_sha, commit_message, ahead: N, behind: N, staged_files: [...], unstaged_files: [...], root_path}`.
- `workspace_resolve-path`: Requires `workspaceId` and `path` (relative to the workspace root). Returns `{absolute_path, exists: bool, type: "file|dir|symlink|not_found"}`.
- `workspace_set-git-context`: Requires `workspaceId` and `branch` (string). Optional `remote` defaults to `"origin"`. Optional `root_path` is a string. Returns `{bound: bool, branch, root_path}`.

## workspace-git-example

```text
# Check current git context before starting work
workspace_get-git-context workspaceId="UKAR"
# Returns: {branch:"dev", remote:"ado", commit_sha:"8de04f6...", ahead:3, behind:0, staged_files:[], unstaged_files:["docs/oracle-guides/agent-spawn.md"]}

# Resolve relative path of a guide
workspace_resolve-path workspaceId="UKAR" path="docs/oracle-guides/domainmap-query.md"
# Returns: {absolute_path:"/Users/alice/Documents/DevLabs/typescript/ukar/docs/oracle-guides/domainmap-query.md", exists:true, type:"file"}

# Bind feature branch to workspace
workspace_set-git-context workspaceId="UKAR" branch="feature/ep-111-oracle-guides" remote="ado"
# Returns: {bound:true, branch:"feature/ep-111-oracle-guides", root_path:"/Users/alice/Documents/..."}
```

## workspace-git-errors

- `workspace_get-git-context` returns `422` `"not a git repository"` if the workspace is not a git repository.
- `workspace_resolve-path` returns `422` `"path outside workspace root"` if `path` traverses outside the workspace root.
- `workspace_set-git-context` returns `404` `"branch not found"` if `branch` does not exist.
- `workspace_get-git-context` returns `commit_sha: null` when the repository has no commits.

## workspace-git-antipatterns

- Do not use `workspace_resolve-path` to check file paths during active edits. Use known paths directly and check with `file_info` if needed.
- Do not bind the workspace to `main` with `workspace_set-git-context` during feature work. Guardrails block direct commits to `main`, and the bound context confuses diff and log output.
- Always call `workspace_get-git-context` before you start a session that commits changes. Check `ahead/behind` and `unstaged_files` for unexpected commits from other agents.
- Do not treat `exists: false` from `workspace_resolve-path` as an error. It only means the file does not exist yet.
