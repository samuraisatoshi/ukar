-- Migration 0086: dedicated oracle_embeddings table.
-- Moves oracle data out of the shared embeddings table (workspace_id='') into
-- its own table. The separation eliminates the workspace_id='' magic sentinel
-- and enforces SRP: the general VectorStore no longer handles oracle data.
CREATE TABLE IF NOT EXISTS oracle_embeddings (
    id         TEXT        NOT NULL PRIMARY KEY,
    namespace  TEXT        NOT NULL DEFAULT 'oracle',
    embedding  vector(768) NOT NULL,
    metadata   JSONB       NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS oracle_embeddings_embedding_idx
    ON oracle_embeddings USING ivfflat (embedding vector_cosine_ops)
    WITH (lists = 32);

-- Migrate existing oracle data from the shared embeddings table.
INSERT INTO oracle_embeddings (id, namespace, embedding, metadata, created_at)
SELECT id, namespace, embedding::vector(768), metadata, now()
FROM embeddings
WHERE namespace = 'oracle'
ON CONFLICT (id) DO NOTHING;

-- Remove migrated rows from the shared table.
DELETE FROM embeddings WHERE namespace = 'oracle';
