CREATE TABLE IF NOT EXISTS onto_module_mine_hashes (
    workspace_id TEXT NOT NULL,
    module_name  TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, module_name)
);
