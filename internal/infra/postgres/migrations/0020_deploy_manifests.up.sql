-- 0020_deploy_manifests: serialised service deployment manifests scoped by
-- workspace, service name, and target environment. payload stores the full
-- manifest as JSONB. updated_at is supplied by the application layer.
CREATE TABLE IF NOT EXISTS deploy_manifests (
    workspace_id TEXT        NOT NULL,
    service      TEXT        NOT NULL,
    env          TEXT        NOT NULL,
    payload      JSONB       NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace_id, service, env)
);
