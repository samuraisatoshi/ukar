CREATE TABLE IF NOT EXISTS ctx_sessions (
    id           TEXT        NOT NULL PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    purpose      TEXT        NOT NULL,
    state        TEXT        NOT NULL DEFAULT 'planning',
    agent_name   TEXT,
    session_type TEXT        NOT NULL DEFAULT 'card-work',
    where_binding TEXT       NOT NULL DEFAULT 'default',
    started_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at  TIMESTAMPTZ,
    summary      TEXT
);

CREATE INDEX IF NOT EXISTS idx_ctx_sessions_workspace ON ctx_sessions (workspace_id);
