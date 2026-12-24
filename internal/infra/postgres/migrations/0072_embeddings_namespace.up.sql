-- EP-080: add namespace column to embeddings for workspace_id × namespace isolation.
-- workspace_id = owner workspace; namespace = data category (vault, code, oracle, etc.)
-- Backfill: rows that used workspace_id as a category string are migrated so that
-- workspace_id becomes '' (global) and namespace captures the former category.

ALTER TABLE embeddings ADD COLUMN IF NOT EXISTS namespace TEXT NOT NULL DEFAULT '';

-- Backfill oracle: was stored as workspace_id='oracle' (no actual workspace owner).
UPDATE embeddings SET workspace_id = '', namespace = 'oracle'
    WHERE workspace_id = 'oracle' AND namespace = '';

-- Backfill infra-topology: was stored as workspace_id='infra-topology'.
UPDATE embeddings SET workspace_id = '', namespace = 'infra-topology'
    WHERE workspace_id = 'infra-topology' AND namespace = '';

-- Composite index for efficient workspace×namespace queries.
CREATE INDEX IF NOT EXISTS embeddings_workspace_namespace_idx
    ON embeddings (workspace_id, namespace);
