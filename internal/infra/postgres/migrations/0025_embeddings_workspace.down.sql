DROP INDEX IF EXISTS embeddings_workspace_idx;
ALTER TABLE embeddings DROP COLUMN IF EXISTS workspace_id;
