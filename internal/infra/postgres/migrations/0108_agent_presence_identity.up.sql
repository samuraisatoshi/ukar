-- 0108 (CD-1232, EP-120 W1): A2A presence identity = (workspace_id, alias) + kind.
-- Presence was keyed only by instance_id = uuid v5(session_id): every Claude Code
-- restart minted a new instance_id -> a new row -> roster pollution. The durable
-- identity is (workspace_id, alias); session_id/instance_id are mutable attributes
-- of the current live instance. `kind` drives differentiated GC.
--
--   fixed     -- resident agent, 1 per workspace, alias = canonical workspace name.
--                Durable: listed even when offline (known workspace member).
--   spawned   -- ephemeral spawned agent, N per workspace, own alias. Reaped on end.
--   transient -- session with no resolvable workspace. Short TTL, never durable.
ALTER TABLE agent_presence
    ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'transient';

-- Durable identity uniqueness: one row per (workspace_id, alias) for fixed/spawned.
-- A restart re-announces the same identity and UPSERTs this row (refreshing
-- instance_id/session_id/heartbeat) instead of inserting a new one. Transient rows
-- (no workspace or no alias) are excluded and stay keyed by instance_id (PK).
CREATE UNIQUE INDEX IF NOT EXISTS agent_presence_identity_idx
    ON agent_presence (workspace_id, alias)
    WHERE kind IN ('fixed', 'spawned') AND workspace_id <> '' AND alias <> '';

CREATE INDEX IF NOT EXISTS agent_presence_kind_idx ON agent_presence (kind);

-- One-time despollution: drop pre-cutover stale rows (no proper identity/kind).
-- Live sessions re-announce on their next heartbeat with a real (workspace, alias)
-- identity; anything not seen within the hour is stale pollution.
DELETE FROM agent_presence WHERE last_seen < now() - interval '1 hour';
