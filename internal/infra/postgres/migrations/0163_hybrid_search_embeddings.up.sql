CREATE EXTENSION IF NOT EXISTS pg_trgm;

ALTER TABLE embeddings
    ADD COLUMN IF NOT EXISTS search_text TEXT GENERATED ALWAYS AS (
        coalesce(metadata->>'_text', '') || ' ' ||
        coalesce(metadata->>'fqn', '') || ' ' ||
        coalesce(metadata->>'entity_fqn', '') || ' ' ||
        coalesce(metadata->>'rule_ids', '') || ' ' ||
        coalesce(metadata->>'capability', '')
    ) STORED;

ALTER TABLE embeddings
    ADD COLUMN IF NOT EXISTS search_tsv tsvector GENERATED ALWAYS AS (
        to_tsvector(
            'pg_catalog.simple',
            coalesce(metadata->>'_text', '') || ' ' ||
            coalesce(metadata->>'fqn', '') || ' ' ||
            coalesce(metadata->>'entity_fqn', '') || ' ' ||
            coalesce(metadata->>'rule_ids', '') || ' ' ||
            coalesce(metadata->>'capability', '')
        )
    ) STORED;

CREATE INDEX IF NOT EXISTS embeddings_search_tsv_gin_idx ON embeddings USING GIN (search_tsv);
CREATE INDEX IF NOT EXISTS embeddings_search_trgm_idx ON embeddings USING GIN (search_text gin_trgm_ops);
CREATE INDEX IF NOT EXISTS embeddings_ws_ns_source_idx ON embeddings (workspace_id, namespace, (metadata->>'source'));
