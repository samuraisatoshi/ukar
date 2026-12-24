-- 0083_iac_catalog.up.sql
-- Canonical catalog: single source of truth for env vars, secrets,
-- parameters, credentials, service and infra dependencies across all services.
CREATE TABLE iac_catalog (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id  TEXT        NOT NULL,
    type          TEXT        NOT NULL,
    name          TEXT        NOT NULL,
    env           TEXT        NOT NULL,
    service       TEXT        NOT NULL,
    description   TEXT        NOT NULL DEFAULT '',
    owner         TEXT        NOT NULL DEFAULT '',
    justification TEXT        NOT NULL DEFAULT '',
    sensitive     BOOLEAN     NOT NULL DEFAULT FALSE,
    lifecycle     TEXT        NOT NULL DEFAULT 'active',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT iac_catalog_natural_key UNIQUE (workspace_id, type, name, env, service)
);

CREATE INDEX iac_catalog_workspace_idx  ON iac_catalog (workspace_id);
CREATE INDEX iac_catalog_type_idx       ON iac_catalog (workspace_id, type);
CREATE INDEX iac_catalog_lifecycle_idx  ON iac_catalog (workspace_id, lifecycle);
CREATE INDEX iac_catalog_service_idx    ON iac_catalog (workspace_id, service);
