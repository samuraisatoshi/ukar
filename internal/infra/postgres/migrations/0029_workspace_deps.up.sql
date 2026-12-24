CREATE TABLE IF NOT EXISTS workspace_deps (
    id          SERIAL PRIMARY KEY,
    source_id   TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    target_id   TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    dep_type    TEXT NOT NULL,
    description TEXT,
    UNIQUE (source_id, target_id)
);
