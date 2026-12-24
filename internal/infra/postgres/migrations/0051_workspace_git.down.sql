ALTER TABLE workspaces
  DROP COLUMN IF EXISTS workspace_type,
  DROP COLUMN IF EXISTS ado_org,
  DROP COLUMN IF EXISTS ado_project,
  DROP COLUMN IF EXISTS ado_repo_id;
