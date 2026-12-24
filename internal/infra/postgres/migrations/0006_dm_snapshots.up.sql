-- 0006_dm_snapshots: point-in-time extraction summary records.
-- created_at is supplied by the application layer (domain never calls time.Now).
CREATE TABLE IF NOT EXISTS dm_snapshots (
    id             TEXT PRIMARY KEY,
    workspace_id   TEXT NOT NULL,
    entity_count   INT NOT NULL,
    relation_count INT NOT NULL,
    count_only     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL
);

-- Supports newest-first listing per workspace.
CREATE INDEX IF NOT EXISTS dm_snapshots_workspace_created_idx
    ON dm_snapshots (workspace_id, created_at DESC);
