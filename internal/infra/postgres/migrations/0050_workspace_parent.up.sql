-- 0050: typed parent-child workspace hierarchy
ALTER TABLE workspaces
    ADD COLUMN IF NOT EXISTS parent_id TEXT REFERENCES workspaces(id) ON DELETE SET NULL;
