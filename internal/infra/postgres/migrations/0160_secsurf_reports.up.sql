-- 0160 (CD-SECSURF-EVALUATOR): security surface reports. A new table only; no existing row changes.
-- report_json keeps the exact report bytes (TEXT, not JSONB, so the key order is kept).
-- The key covers the commit, the rule set, the resolver inputs and the evidence, so one key has one report.
CREATE TABLE IF NOT EXISTS secsurf_reports (
    report_key   TEXT        PRIMARY KEY,
    workspace_id TEXT        NOT NULL,
    commit_sha   TEXT        NOT NULL,
    clean        BOOLEAN     NOT NULL,
    summary      JSONB       NOT NULL,
    report_json  TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS secsurf_reports_ws_commit_idx ON secsurf_reports (workspace_id, commit_sha, created_at DESC);
