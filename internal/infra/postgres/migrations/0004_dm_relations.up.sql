-- 0004_dm_relations: directed code-graph edges between entities.
-- No hard FK on from_fqn / to_fqn: to_fqn may reference external/stdlib FQNs
-- that are not present in dm_entities. Resilience takes priority over
-- referential integrity at this boundary.
CREATE TABLE IF NOT EXISTS dm_relations (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    from_fqn     TEXT NOT NULL,
    to_fqn       TEXT NOT NULL,
    kind         TEXT NOT NULL,
    confidence   REAL NOT NULL DEFAULT 1,
    metadata     JSONB NOT NULL DEFAULT '{}'
);

-- Supports forward traversal (outgoing edges from a node).
CREATE INDEX IF NOT EXISTS dm_relations_from_idx
    ON dm_relations (workspace_id, from_fqn);

-- Supports reverse traversal (incoming edges to a node).
CREATE INDEX IF NOT EXISTS dm_relations_to_idx
    ON dm_relations (workspace_id, to_fqn);
