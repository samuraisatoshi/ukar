CREATE TABLE IF NOT EXISTS ctx_checkpoints (
    id             TEXT        NOT NULL PRIMARY KEY,
    session_id     TEXT        NOT NULL REFERENCES ctx_sessions(id) ON DELETE CASCADE,
    sequence       INT         NOT NULL,
    content        TEXT        NOT NULL,
    current_action TEXT,
    plan_state     TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, sequence)
);
