-- Add git_workspace_id to bind a context session to a specific git workspace.
ALTER TABLE ctx_sessions
  ADD COLUMN IF NOT EXISTS git_workspace_id TEXT
    REFERENCES workspaces(id) ON DELETE SET NULL;
