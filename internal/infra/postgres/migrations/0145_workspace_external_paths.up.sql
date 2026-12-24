CREATE TABLE IF NOT EXISTS workspace_external_paths (
    id           SERIAL      PRIMARY KEY,
    workspace_id TEXT        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    path         TEXT        NOT NULL,
    reason       TEXT,
    approved_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, path)
);
