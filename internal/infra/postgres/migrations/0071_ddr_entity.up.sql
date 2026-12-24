CREATE TABLE ddr (
    id                    TEXT PRIMARY KEY,
    workspace_id          TEXT NOT NULL,
    title                 TEXT NOT NULL,
    decision              TEXT NOT NULL,
    alternatives_rejected TEXT[] NOT NULL DEFAULT '{}',
    rationale             TEXT NOT NULL,
    confidence            DOUBLE PRECISION NOT NULL DEFAULT 0.8,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ddr_workspace ON ddr (workspace_id);
