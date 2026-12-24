-- 0074_domainmap_job_timestamps (CD-919): persist last finished_at per
-- workspace+job-type so ReviewFreshnessGate survives ukar-core restarts.
CREATE TABLE IF NOT EXISTS domainmap_job_timestamps (
    workspace_id TEXT        NOT NULL,
    job_type     TEXT        NOT NULL,
    finished_at  TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace_id, job_type)
);
