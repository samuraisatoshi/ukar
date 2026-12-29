CREATE TABLE IF NOT EXISTS workspace_host_bindings (
    workspace_id   TEXT        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    host_id        TEXT        NOT NULL,
    directory      TEXT        NOT NULL,
    git_root       TEXT,
    vault_rel      TEXT,
    external_paths JSONB       NOT NULL DEFAULT '[]'::jsonb,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, host_id)
);

CREATE INDEX IF NOT EXISTS idx_workspace_host_bindings_host_dir
    ON workspace_host_bindings (host_id, directory);
