CREATE TABLE IF NOT EXISTS workspace_circuit_breakers (
    workspace_id   TEXT        NOT NULL PRIMARY KEY,
    state          TEXT        NOT NULL DEFAULT 'closed'
                               CHECK (state IN ('closed', 'open', 'half_open')),
    failures       INTEGER     NOT NULL DEFAULT 0,
    threshold      INTEGER     NOT NULL DEFAULT 3,
    reset_timeout  BIGINT      NOT NULL DEFAULT 30000000000, -- nanoseconds (30s)
    opened_at      TIMESTAMPTZ,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
