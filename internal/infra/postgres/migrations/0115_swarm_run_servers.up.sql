-- 0115 (CD-SWARM-OPENCODE-WIRING, EP-SWARM-OPENCODE-BACKEND): durable record of
-- the opencode serve process backing a swarm run's workers.
--
-- UNLOGGED like agent_environments (0110) and agent_presence: this is a shadow
-- observability copy of in-memory Supervisor state, not a hard dependency —
-- if Postgres crashes and truncates it, the in-memory Supervisor keeps
-- running the actual processes unaffected. Written best-effort by the
-- swarmopencode adapter; a write failure never blocks StartWorker.
--
-- password is DELIBERATELY NOT persisted here: it is a live credential for an
-- in-process HTTP server, needed only by the in-memory Supervisor/Client that
-- already hold it — writing it to disk would be a credential-at-rest with no
-- operational upside.
CREATE UNLOGGED TABLE IF NOT EXISTS swarm_run_servers (
    run_id       TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL DEFAULT '',
    port         INTEGER NOT NULL,
    pid          INTEGER NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS swarm_run_servers_workspace_idx ON swarm_run_servers (workspace_id);
