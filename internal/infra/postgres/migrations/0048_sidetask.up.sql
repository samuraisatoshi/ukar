-- 0048: side_tasks — operational decision log
-- SideTasks are append-friendly knowledge-base records. UPDATE is allowed
-- only for closing (status + actual_outcome + resolved_at). DELETE is
-- intentionally permitted for cleanup (unlike DLQ which is audit-critical).

CREATE SEQUENCE IF NOT EXISTS side_task_seq START 1;

CREATE TABLE IF NOT EXISTS side_tasks (
    id               TEXT        NOT NULL DEFAULT 'ST-' || lpad(nextval('side_task_seq')::text, 4, '0'),
    title            TEXT        NOT NULL,
    category         TEXT        NOT NULL DEFAULT 'operational',
    parent_card      TEXT,
    epic_id          TEXT,
    sprint_id        TEXT,
    session_id       TEXT,
    reason           TEXT        NOT NULL,
    decision         TEXT        NOT NULL,
    action           TEXT        NOT NULL,
    expected_outcome TEXT        NOT NULL,
    actual_outcome   TEXT,
    status           TEXT        NOT NULL DEFAULT 'open',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at      TIMESTAMPTZ,
    PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_side_tasks_status      ON side_tasks(status);
CREATE INDEX IF NOT EXISTS idx_side_tasks_parent_card ON side_tasks(parent_card);
CREATE INDEX IF NOT EXISTS idx_side_tasks_sprint_id   ON side_tasks(sprint_id);
CREATE INDEX IF NOT EXISTS idx_side_tasks_session_id  ON side_tasks(session_id);
