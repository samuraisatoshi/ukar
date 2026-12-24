-- 0134_usermodel_observations (EP-USER-MODEL-PORTABLE): append-only store for
-- usermodel.Observation. workspace_id is nullable — NULL means the
-- observation is global/cross-workspace and is its own isolation partition,
-- never compared against a specific workspace's rows (enforced in
-- UserModelService.Reconcile, not here). topic is the mandatory grouping key
-- Reconcile uses to find conflicting observations for the same
-- (workspace_id, topic) pair; the composite index below backs both the
-- ListActive scan and the SELECT ... FOR UPDATE lock Reconcile takes over
-- that pair. Rows are never deleted and only superseded/supersedes_id are
-- ever updated after insert (see usermodel.Store.Supersede).
CREATE TABLE IF NOT EXISTS usermodel_observations (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT,
    host_id       TEXT NOT NULL,
    type          TEXT NOT NULL,
    topic         TEXT NOT NULL,
    claim         TEXT NOT NULL,
    evidence      TEXT NOT NULL DEFAULT '',
    confidence    DOUBLE PRECISION NOT NULL DEFAULT 0,
    superseded    BOOLEAN NOT NULL DEFAULT FALSE,
    supersedes_id TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_usermodel_observations_workspace_topic
    ON usermodel_observations (workspace_id, topic);
