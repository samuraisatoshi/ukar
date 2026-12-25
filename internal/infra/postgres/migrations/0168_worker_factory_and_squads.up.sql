-- ADR-016: Persist per-workspace worker factory routing and workspace-scoped squads.
CREATE TABLE IF NOT EXISTS worker_factory_routing (
    workspace_id     TEXT PRIMARY KEY,
    default_factory  TEXT NOT NULL DEFAULT 'native',
    reviewer_factory TEXT NOT NULL DEFAULT '',
    preferred_auth   TEXT NOT NULL DEFAULT '',
    role_bindings    JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_worker_factory_routing_ws_lower
    ON worker_factory_routing (lower(workspace_id));

CREATE TABLE IF NOT EXISTS agent_squads (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name         TEXT NOT NULL,
    members      JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_squads_workspace
    ON agent_squads (lower(workspace_id), created_at DESC);
