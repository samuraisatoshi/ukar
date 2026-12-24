-- 0017_iac_domains: infrastructure domains managed within a workspace. depends_on
-- holds an ordered list of domain names this domain depends on (application-layer
-- enforced DAG). updated_at is supplied by the application layer.
CREATE TABLE IF NOT EXISTS iac_domains (
    workspace_id TEXT        NOT NULL,
    name         TEXT        NOT NULL,
    status       TEXT        NOT NULL,
    depends_on   JSONB       NOT NULL DEFAULT '[]',
    updated_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace_id, name)
);
