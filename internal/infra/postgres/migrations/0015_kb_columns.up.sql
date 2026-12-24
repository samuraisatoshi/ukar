-- 0015_kb_columns: per-workspace board columns and their WIP limits. status is
-- the CardStatus the column represents; wip_limit of 0 means unlimited.
-- position orders the columns for display.
CREATE TABLE IF NOT EXISTS kb_columns (
    workspace_id TEXT NOT NULL,
    status       TEXT NOT NULL,
    title        TEXT NOT NULL,
    wip_limit    INT NOT NULL DEFAULT 0,
    position     INT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, status)
);
