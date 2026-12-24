CREATE TABLE IF NOT EXISTS context_failed_attempts (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    card_id TEXT NOT NULL DEFAULT '',
    task_id TEXT NOT NULL DEFAULT '',
    approach TEXT NOT NULL,
    error_summary TEXT NOT NULL,
    error_fingerprint TEXT NOT NULL,
    premise_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_context_failed_attempts_ws_card_fp
    ON context_failed_attempts (workspace_id, card_id, error_fingerprint);

CREATE INDEX IF NOT EXISTS idx_context_failed_attempts_ws_session_created
    ON context_failed_attempts (workspace_id, session_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_context_failed_attempts_ws_session_fp
    ON context_failed_attempts (workspace_id, session_id, error_fingerprint);

CREATE INDEX IF NOT EXISTS idx_context_failed_attempts_ws_created
    ON context_failed_attempts (workspace_id, created_at DESC);
