-- EP-116 W1 (CD-1143): runbooks — named, versioned command sequences a human
-- executes via ukar-cli. Workspace-scoped; steps stored as JSONB.
CREATE TABLE IF NOT EXISTS runbooks (
    id           TEXT        NOT NULL,
    workspace_id TEXT        NOT NULL,
    title        TEXT        NOT NULL,
    description  TEXT        NOT NULL DEFAULT '',
    steps        JSONB       NOT NULL DEFAULT '[]'::jsonb,
    version      INT         NOT NULL DEFAULT 1,
    active       BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);

CREATE INDEX IF NOT EXISTS idx_runbooks_ws_active ON runbooks (workspace_id, active);
