DROP INDEX IF EXISTS embeddings_ws_ns_source_idx;
DROP INDEX IF EXISTS embeddings_search_trgm_idx;
DROP INDEX IF EXISTS embeddings_search_tsv_gin_idx;

ALTER TABLE embeddings DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE embeddings DROP COLUMN IF EXISTS search_text;
