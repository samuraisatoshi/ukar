-- 0055_workspace_tips.up.sql
-- Workspace knowledge tips with deduplication by content hash.

CREATE TABLE workspace_tips (
    id             TEXT        PRIMARY KEY,
    workspace_id   TEXT        NOT NULL,
    content        TEXT        NOT NULL,
    category       TEXT        NOT NULL DEFAULT 'functional',
    content_hash   TEXT        GENERATED ALWAYS AS (encode(sha256(content::bytea), 'hex')) STORED,
    rag_indexed_at TIMESTAMPTZ NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, content_hash)
);

CREATE INDEX ON workspace_tips USING GIN (to_tsvector('pg_catalog.simple', category));
