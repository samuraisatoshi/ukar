CREATE TABLE IF NOT EXISTS dm_domain_roots (
    workspace_id TEXT NOT NULL,
    name         TEXT NOT NULL,
    path         TEXT NOT NULL,
    language     TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, name)
);
