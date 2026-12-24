-- 0019_iac_drift: records detected drift between desired and actual state for a
-- resource field. want/got hold the serialised desired vs observed values.
-- detected_at is supplied by the application layer.
CREATE TABLE IF NOT EXISTS iac_drift (
    id          BIGSERIAL   PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    domain       TEXT        NOT NULL,
    resource     TEXT        NOT NULL,
    kind         TEXT        NOT NULL,
    field        TEXT        NOT NULL,
    want         TEXT        NOT NULL DEFAULT '',
    got          TEXT        NOT NULL DEFAULT '',
    detected_at  TIMESTAMPTZ NOT NULL
);

-- Supports querying all drift entries for a workspace/domain pair.
CREATE INDEX IF NOT EXISTS iac_drift_workspace_domain_idx
    ON iac_drift (workspace_id, domain);
