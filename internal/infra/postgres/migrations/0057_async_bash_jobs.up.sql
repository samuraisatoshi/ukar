CREATE TABLE IF NOT EXISTS async_bash_jobs (
	job_id       TEXT        NOT NULL PRIMARY KEY,
	workspace_id TEXT        NOT NULL,
	command      TEXT        NOT NULL,
	env          TEXT        NOT NULL DEFAULT '',
	workdir      TEXT        NOT NULL DEFAULT '',
	status       TEXT        NOT NULL DEFAULT 'pending',
	pid          INTEGER     NOT NULL DEFAULT 0,
	log_path     TEXT        NOT NULL DEFAULT '',
	exit_code    INTEGER,
	started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	finished_at  TIMESTAMPTZ,
	expires_at   TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_async_bash_jobs_workspace ON async_bash_jobs(workspace_id);
CREATE INDEX IF NOT EXISTS idx_async_bash_jobs_expires  ON async_bash_jobs(expires_at);
