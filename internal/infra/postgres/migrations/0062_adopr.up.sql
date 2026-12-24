CREATE TABLE IF NOT EXISTS adopr_pull_requests (
    id              INTEGER     NOT NULL,
    repository_id   TEXT        NOT NULL,
    project_id      TEXT        NOT NULL,
    title           TEXT        NOT NULL,
    description     TEXT        NOT NULL DEFAULT '',
    status          TEXT        NOT NULL DEFAULT 'active'
                                CHECK (status IN ('draft', 'active', 'abandoned', 'completed')),
    is_draft        BOOLEAN     NOT NULL DEFAULT FALSE,
    source_branch   TEXT        NOT NULL,
    target_branch   TEXT        NOT NULL,
    author_id       TEXT        NOT NULL DEFAULT '',
    author_name     TEXT        NOT NULL DEFAULT '',
    author_unique   TEXT        NOT NULL DEFAULT '',
    merge_commit    TEXT        NOT NULL DEFAULT '',
    url             TEXT        NOT NULL DEFAULT '',
    reviewers       JSONB       NOT NULL DEFAULT '[]',
    threads         JSONB       NOT NULL DEFAULT '[]',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at       TIMESTAMPTZ,
    PRIMARY KEY (id, repository_id)
);

CREATE INDEX IF NOT EXISTS adopr_pr_project ON adopr_pull_requests (project_id);
CREATE INDEX IF NOT EXISTS adopr_pr_status  ON adopr_pull_requests (status);
CREATE INDEX IF NOT EXISTS adopr_pr_source  ON adopr_pull_requests (source_branch);
CREATE INDEX IF NOT EXISTS adopr_pr_target  ON adopr_pull_requests (target_branch);
CREATE INDEX IF NOT EXISTS adopr_pr_author  ON adopr_pull_requests (author_id);
CREATE INDEX IF NOT EXISTS adopr_pr_updated ON adopr_pull_requests (updated_at DESC);
