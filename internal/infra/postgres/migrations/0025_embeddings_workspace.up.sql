-- CD-087: scope embeddings by workspace so vector search/cleanup are tenant-safe.
-- Default '' keeps existing rows (and the global RAG store) working; domain-map
-- writes its real workspace id. Btree index lets the planner pre-filter by
-- workspace before the ANN ordering.
ALTER TABLE embeddings ADD COLUMN IF NOT EXISTS workspace_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS embeddings_workspace_idx ON embeddings (workspace_id);
