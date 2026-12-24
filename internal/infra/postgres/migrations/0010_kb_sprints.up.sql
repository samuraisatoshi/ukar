-- 0010_kb_sprints: fixed time-box grouping of cards with planned/actual
-- velocity. Lifecycle status: planning | active | closed. Timestamps are
-- supplied by the application layer.
CREATE TABLE IF NOT EXISTS kb_sprints (
    id               TEXT PRIMARY KEY,
    workspace_id     TEXT NOT NULL,
    name             TEXT NOT NULL,
    goal             TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL,
    velocity_planned INT NOT NULL DEFAULT 0,
    velocity_actual  INT NOT NULL DEFAULT 0,
    created_at       TIMESTAMPTZ NOT NULL,
    started_at       TIMESTAMPTZ,
    closed_at        TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS kb_sprints_workspace_status_idx
    ON kb_sprints (workspace_id, status);
