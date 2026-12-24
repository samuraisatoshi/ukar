-- 0016_iac_config: key/value configuration store scoped per workspace, domain
-- environment. secret flag marks values that must be redacted in logs/UI.
-- updated_at is supplied by the application layer.
CREATE TABLE IF NOT EXISTS iac_config (
    workspace_id TEXT        NOT NULL,
    name         TEXT        NOT NULL,
    env          TEXT        NOT NULL,
    value        TEXT        NOT NULL DEFAULT '',
    secret       BOOL        NOT NULL DEFAULT false,
    updated_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace_id, name, env)
);

-- Supports listing all config entries for a workspace/env pair.
CREATE INDEX IF NOT EXISTS iac_config_workspace_env_idx
    ON iac_config (workspace_id, env);
