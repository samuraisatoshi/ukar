DROP INDEX IF EXISTS dm_entities_workspace_file_idx;
ALTER TABLE dm_entities DROP COLUMN IF EXISTS end_line;
