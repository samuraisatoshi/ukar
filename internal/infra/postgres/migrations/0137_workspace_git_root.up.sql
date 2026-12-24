-- CD-WORKSPACE-GITROOT-FIELD: exact git checkout used by worktree/dispatch git
-- operations, separate from `directory` (the broad prefix used for
-- workspace.info discovery via FindByDirectoryPrefix — may be a parent
-- folder containing sibling git checkouts, not itself a git repo root).
ALTER TABLE workspaces
  ADD COLUMN IF NOT EXISTS git_root TEXT;
