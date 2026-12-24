-- 0021_deploy_pipelines: deployment pipeline runs tracking a service through its
-- promotion stages. status values: pending | running | succeeded | failed |
-- cancelled. created_at/updated_at are supplied by the application layer.
CREATE TABLE IF NOT EXISTS deploy_pipelines (
    id           TEXT        PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    service      TEXT        NOT NULL,
    env          TEXT        NOT NULL,
    status       TEXT        NOT NULL,
    stage        TEXT        NOT NULL,
    version      TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

-- Supports listing pipelines for a given service within a workspace.
CREATE INDEX IF NOT EXISTS deploy_pipelines_workspace_service_idx
    ON deploy_pipelines (workspace_id, service);
-- Supports WIP / status dashboard queries.
CREATE INDEX IF NOT EXISTS deploy_pipelines_workspace_status_idx
    ON deploy_pipelines (workspace_id, status);
