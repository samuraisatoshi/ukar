-- 0003_dm_entities: code-entity symbol table for the domainmap bounded context.
-- embedding_id references embeddings(id) with ON DELETE SET NULL — reuses the
-- existing pgvector embeddings table; no new vector column or index is created.
CREATE TABLE IF NOT EXISTS dm_entities (
    workspace_id TEXT NOT NULL,
    fqn          TEXT NOT NULL,
    kind         TEXT NOT NULL,
    name         TEXT,
    package      TEXT,
    file         TEXT,
    line         INT,
    embedding_id TEXT REFERENCES embeddings(id) ON DELETE SET NULL,
    metadata     JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (workspace_id, fqn)
);

-- Supports efficient listing and filtering by entity kind within a workspace.
CREATE INDEX IF NOT EXISTS dm_entities_workspace_kind_idx
    ON dm_entities (workspace_id, kind);
