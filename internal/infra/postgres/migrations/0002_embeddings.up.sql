CREATE TABLE IF NOT EXISTS embeddings (
    id        TEXT PRIMARY KEY,
    embedding vector(768) NOT NULL,
    metadata  JSONB NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS embeddings_embedding_idx ON embeddings USING hnsw (embedding vector_cosine_ops);
