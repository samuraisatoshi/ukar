-- EP-118 / CD-1182: content-hash per entity for incremental embedding.
-- Unchanged entities keep their embedding_id across re-analyze (no re-embed).
ALTER TABLE dm_entities
    ADD COLUMN IF NOT EXISTS content_hash TEXT NOT NULL DEFAULT '';
