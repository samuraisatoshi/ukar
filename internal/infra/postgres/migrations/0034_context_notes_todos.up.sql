CREATE TABLE IF NOT EXISTS ctx_notes (
    id           TEXT        NOT NULL PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    session_id   TEXT        REFERENCES ctx_sessions(id) ON DELETE SET NULL,
    content      TEXT        NOT NULL,
    type         TEXT        NOT NULL DEFAULT 'note',
    tags         JSONB       NOT NULL DEFAULT '[]',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ctx_todos (
    id           TEXT        NOT NULL PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    session_id   TEXT        REFERENCES ctx_sessions(id) ON DELETE SET NULL,
    content      TEXT        NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'open',
    priority     INT         NOT NULL DEFAULT 3,
    tags         JSONB       NOT NULL DEFAULT '[]',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
