CREATE TABLE IF NOT EXISTS workspace_degradation_log (
    id           TEXT        NOT NULL PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    from_status  TEXT        NOT NULL,
    to_status    TEXT        NOT NULL,
    occurred_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_wdl_workspace_occurred
    ON workspace_degradation_log (workspace_id, occurred_at DESC);

-- Enforce append-only semantics at the DB level.
REVOKE UPDATE, DELETE, TRUNCATE ON workspace_degradation_log FROM PUBLIC;
