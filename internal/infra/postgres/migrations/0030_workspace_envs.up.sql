CREATE TABLE IF NOT EXISTS workspace_envs (
    id           SERIAL PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    key          TEXT NOT NULL,
    value        TEXT NOT NULL,
    UNIQUE (workspace_id, key)
);
