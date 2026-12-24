-- Migration 0086 rollback: restore oracle data to the shared embeddings table.
-- embeddings has no created_at column (never added by any migration) —
-- oracle_embeddings.created_at is dropped here, not carried over.
INSERT INTO embeddings (id, workspace_id, namespace, embedding, metadata)
SELECT id, '', namespace, embedding::vector(768), metadata
FROM oracle_embeddings
ON CONFLICT (id) DO NOTHING;

DROP TABLE IF EXISTS oracle_embeddings;
