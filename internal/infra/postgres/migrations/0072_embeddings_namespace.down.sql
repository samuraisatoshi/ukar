DROP INDEX IF EXISTS embeddings_workspace_namespace_idx;
ALTER TABLE embeddings DROP COLUMN IF EXISTS namespace;
