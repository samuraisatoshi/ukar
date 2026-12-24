-- Add workspace classification and ADO repository coordinates.
ALTER TABLE workspaces
  ADD COLUMN IF NOT EXISTS workspace_type TEXT NOT NULL DEFAULT 'standalone',
  ADD COLUMN IF NOT EXISTS ado_org        TEXT,
  ADD COLUMN IF NOT EXISTS ado_project    TEXT,
  ADD COLUMN IF NOT EXISTS ado_repo_id    TEXT;
