-- 0100 (CD-1131, EP-093): durable A2A session presence (roster).
-- Replaces the ephemeral in-memory-only roster with a PG-backed durable store so
-- presence survives ukar-core restart and idle sessions stay discoverable. workspace_id
-- is attribution (which domain an agent represents), NOT an isolation filter —
-- discovery is cross-workspace (global). instance_id = uuid v5 of the session_id,
-- matching the inbox/topic delivery target.
--
-- UNLOGGED (CD-1131): presence is hi-frequency (periodic heartbeat) and transient.
-- UNLOGGED skips the WAL -> cheap writes, and the table SURVIVES a normal ukar-core
-- process restart (Postgres keeps running) — exactly the failure we fix. It is only
-- truncated if Postgres itself crashes, after which heartbeats rebuild it. Liveness
-- lives here; DURABLE existence = workspace registry + workspace_id; DURABLE messaging
-- = agent_inbox (LOGGED), not this table.
CREATE UNLOGGED TABLE IF NOT EXISTS agent_presence (
    instance_id    TEXT PRIMARY KEY,
    session_id     TEXT NOT NULL,
    workspace_id   TEXT NOT NULL DEFAULT '',
    client         TEXT NOT NULL DEFAULT '',
    cwd            TEXT NOT NULL DEFAULT '',
    branch         TEXT NOT NULL DEFAULT '',
    model          TEXT NOT NULL DEFAULT '',
    alias          TEXT NOT NULL DEFAULT '',
    last_seen      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_heartbeat TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Indexed lookups for the hot paths: resolve-by-session, resolve-by-alias,
-- filter-by-workspace, and liveness scans by last_seen.
CREATE INDEX IF NOT EXISTS agent_presence_session_idx   ON agent_presence (session_id);
CREATE INDEX IF NOT EXISTS agent_presence_alias_idx     ON agent_presence (alias) WHERE alias <> '';
CREATE INDEX IF NOT EXISTS agent_presence_workspace_idx ON agent_presence (workspace_id);
CREATE INDEX IF NOT EXISTS agent_presence_lastseen_idx  ON agent_presence (last_seen);
