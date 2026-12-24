-- Oracle guide staleness watch (CD-ORACLE-STALENESS-WATCH-T03, EP-106 Wave
-- 4): persists oraclestale.GuideStatus rows produced by StatusTracker —
-- one row per tool_name, tracking the ok -> needs_review lifecycle plus the
-- commit evidence (sha + files) that triggered the last transition.
CREATE TABLE IF NOT EXISTS oracle_guide_status (
    tool_name          TEXT PRIMARY KEY,
    status              TEXT NOT NULL DEFAULT 'ok',
    last_commit_sha     TEXT NOT NULL DEFAULT '',
    last_commit_files   JSONB NOT NULL DEFAULT '[]',
    marked_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_oracle_guide_status_status ON oracle_guide_status(status);
