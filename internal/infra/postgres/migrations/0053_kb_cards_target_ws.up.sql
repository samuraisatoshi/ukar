ALTER TABLE kb_cards
  ADD COLUMN IF NOT EXISTS target_workspace_id TEXT REFERENCES workspaces(id) ON DELETE SET NULL;
