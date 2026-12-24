-- CardTask: atomic unit of work decomposed from a parent Card (RF-15).
-- FSM lifecycle: draft → ready → doing → validated → integrated.
CREATE TABLE IF NOT EXISTS card_tasks (
    id                TEXT        NOT NULL PRIMARY KEY,
    card_id           TEXT        NOT NULL,          -- parent Card reference (traceability RF-15)
    status            TEXT        NOT NULL DEFAULT 'draft',
    worktree_path     TEXT        NOT NULL DEFAULT '',
    validation_report TEXT        NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at        TIMESTAMPTZ,
    validated_at      TIMESTAMPTZ
);

-- TaskContract: immutable spec delivered to teammate (RF-16).
-- Stored as a separate table to allow independent querying and to
-- keep card_tasks narrow.
CREATE TABLE IF NOT EXISTS card_task_contracts (
    task_id              TEXT     NOT NULL PRIMARY KEY REFERENCES card_tasks(id) ON DELETE CASCADE,
    card_id              TEXT     NOT NULL,
    card_summary         TEXT     NOT NULL,
    unit_type            TEXT     NOT NULL,
    unit_name            TEXT     NOT NULL,
    preconditions        JSONB    NOT NULL DEFAULT '[]',
    postconditions       JSONB    NOT NULL DEFAULT '[]',
    invariants_ref       JSONB    NOT NULL DEFAULT '[]',
    acceptance_criteria  JSONB    NOT NULL DEFAULT '[]',
    dependencies         JSONB    NOT NULL DEFAULT '[]',
    allowed_tools        JSONB    NOT NULL DEFAULT '[]'
);

CREATE INDEX IF NOT EXISTS idx_card_tasks_card_id
    ON card_tasks (card_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_card_tasks_status
    ON card_tasks (status);
