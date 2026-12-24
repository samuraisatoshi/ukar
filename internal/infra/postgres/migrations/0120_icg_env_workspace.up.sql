CREATE TABLE icg_env_workspace (
    env          TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
