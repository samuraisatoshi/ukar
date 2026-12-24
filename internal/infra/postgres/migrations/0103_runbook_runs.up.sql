-- EP-116 W1 (CD-1144): audit trail of runbook executions driven by ukar-cli.
CREATE TABLE IF NOT EXISTS runbook_runs (
    id           TEXT        NOT NULL,
    workspace_id TEXT        NOT NULL,
    runbook_id   TEXT        NOT NULL,
    status       TEXT        NOT NULL,
    actor        TEXT        NOT NULL DEFAULT '',
    started_at   TIMESTAMPTZ NOT NULL,
    finished_at  TIMESTAMPTZ NOT NULL,
    steps        JSONB       NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);

CREATE INDEX IF NOT EXISTS idx_runbook_runs_ws_rb ON runbook_runs (workspace_id, runbook_id, started_at DESC);
