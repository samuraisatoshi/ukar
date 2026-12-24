-- Oracle guide-draft factory review queue (CD-ORACLE-GUIDE-FACTORY-T04,
-- EP-106 Wave 3): persists guidefactory.ReviewItem rows produced by the
-- GF-T01/T02/T03 pipeline (grounding -> LLM draft -> lint), one row per
-- Enqueue call, tracking the pending_review -> approved|rejected lifecycle.
CREATE TABLE IF NOT EXISTS oracle_guide_drafts (
    id            TEXT PRIMARY KEY,
    tool_name     TEXT NOT NULL,
    markdown      TEXT NOT NULL,
    go_file       TEXT NOT NULL DEFAULT '',
    ts_file       TEXT NOT NULL DEFAULT '',
    model         TEXT NOT NULL DEFAULT '',
    lint_passed   BOOLEAN NOT NULL DEFAULT FALSE,
    lint_issues   JSONB NOT NULL DEFAULT '[]',
    status        TEXT NOT NULL DEFAULT 'pending_review',
    reject_reason TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_oracle_guide_drafts_status ON oracle_guide_drafts(status);
