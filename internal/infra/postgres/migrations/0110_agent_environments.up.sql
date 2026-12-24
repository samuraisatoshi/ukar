-- 0110 (CD-1259, EP-121 W7): durable environment registry (control plane).
-- After an ukar-core restart the in-memory provisioner maps (swarm SelectorProvisioner
-- and WorktreeProvisioner; cardtask.dispatch's task.WorktreePath) are wiped, so the
-- agent loses track of which worktree environments exist, who owns them,
-- their purpose, and whether they are orphaned. This table is the durable, UKAR-semantic
-- counterpart, mirroring agent_presence (EP-120): the registry of provisioned
-- environments, reconciled against runtime truth (worktree ListActive).
--
-- UNLOGGED (like agent_presence, CD-1131): the durability model is identical — WAL-free
-- writes that SURVIVE a normal ukar-core process restart (Postgres keeps running) and are
-- only truncated if Postgres itself crashes, after which the next provision/reconcile
-- rebuilds the rows. env_id is the durable key: the worktree's logical id (workerID/taskID).
CREATE UNLOGGED TABLE IF NOT EXISTS agent_environments (
    env_id       TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL DEFAULT '',
    kind         TEXT NOT NULL DEFAULT 'worktree',
    branch       TEXT NOT NULL DEFAULT '',
    path         TEXT NOT NULL DEFAULT '',
    repo_root    TEXT NOT NULL DEFAULT '',
    owner        TEXT NOT NULL DEFAULT '',
    owner_kind   TEXT NOT NULL DEFAULT '',
    purpose      TEXT NOT NULL DEFAULT '',
    card_id      TEXT NOT NULL DEFAULT '',
    task_id      TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL DEFAULT 'active',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Hot paths: filter-by-workspace (registry-list), filter-by-owner (whose is it),
-- filter-by-state (reap orphan/idle), and age scans by last_seen.
CREATE INDEX IF NOT EXISTS agent_environments_workspace_idx ON agent_environments (workspace_id);
CREATE INDEX IF NOT EXISTS agent_environments_owner_idx     ON agent_environments (owner) WHERE owner <> '';
CREATE INDEX IF NOT EXISTS agent_environments_state_idx     ON agent_environments (state);
CREATE INDEX IF NOT EXISTS agent_environments_lastseen_idx  ON agent_environments (last_seen);
