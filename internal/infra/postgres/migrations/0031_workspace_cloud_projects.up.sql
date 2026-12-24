CREATE TABLE IF NOT EXISTS workspace_cloud_projects (
    id           SERIAL  PRIMARY KEY,
    workspace_id TEXT    NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   TEXT    NOT NULL,
    provider     TEXT    NOT NULL,
    env          TEXT    NOT NULL,
    is_default   BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (workspace_id, project_id, env)
);
