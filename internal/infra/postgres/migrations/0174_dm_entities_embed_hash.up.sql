-- Decouple rich RAG embedding hash from pure code symbol content_hash.
ALTER TABLE dm_entities
    ADD COLUMN IF NOT EXISTS embed_hash TEXT NOT NULL DEFAULT '';
