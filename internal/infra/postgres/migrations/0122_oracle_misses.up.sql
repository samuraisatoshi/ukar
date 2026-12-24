-- Oracle-search miss telemetry (CD-ORACLE-MISS-TELEMETRY / CT-ORAMISS-1):
-- every oracle-search whose best result scored below the configured
-- threshold (or returned nothing) is logged here, async/best-effort, for
-- oracle.gaps-report to cluster into a prioritized documentation gap queue.
CREATE TABLE IF NOT EXISTS oracle_misses (
    id           TEXT PRIMARY KEY,
    query        TEXT NOT NULL,
    best_score   REAL NOT NULL DEFAULT 0,
    workspace_id TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_oracle_misses_created_at ON oracle_misses(created_at DESC);
