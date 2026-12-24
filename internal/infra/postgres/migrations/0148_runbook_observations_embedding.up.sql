-- 0148_runbook_observations_embedding (CD-RUNBOOKFORGE-FUZZY-ENABLE): add the
-- embedding column that the detector's optional fuzzy stage searches. Nullable:
-- observations recorded in exact-hash-only mode (no embedder wired) store NULL,
-- and the similarity search filters `embedding IS NOT NULL`. vector(768) matches
-- embeddinggemma (vector.Dimensions) and the shared embeddings table. hnsw +
-- vector_cosine_ops mirrors the embeddings table's index (0002).
ALTER TABLE runbook_observations ADD COLUMN IF NOT EXISTS embedding vector(768);

CREATE INDEX IF NOT EXISTS runbook_observations_embedding_idx
    ON runbook_observations USING hnsw (embedding vector_cosine_ops);
