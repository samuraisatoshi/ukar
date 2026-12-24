CREATE TABLE IF NOT EXISTS semantic_links (
    id               TEXT PRIMARY KEY,
    workspace_id     TEXT NOT NULL,
    source_type      TEXT NOT NULL,
    source_id        TEXT NOT NULL,
    target_type      TEXT NOT NULL,
    target_id        TEXT NOT NULL,
    kind             TEXT NOT NULL,
    weight           DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    activation_count INT NOT NULL DEFAULT 0,
    created_by       TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, source_type, source_id, target_type, target_id, kind)
);
CREATE INDEX IF NOT EXISTS idx_sl_src ON semantic_links(workspace_id, source_type, source_id);
CREATE INDEX IF NOT EXISTS idx_sl_tgt ON semantic_links(workspace_id, target_type, target_id);
