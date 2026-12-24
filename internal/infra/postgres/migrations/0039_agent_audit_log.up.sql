CREATE TABLE IF NOT EXISTS agent_audit_log (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type  TEXT        NOT NULL,
    agent_id    TEXT        REFERENCES agent_profiles(id) ON DELETE SET NULL,
    instance_id UUID,
    handoff_id  UUID,
    payload     JSONB       NOT NULL DEFAULT '{}',
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_audit_agent_occurred
    ON agent_audit_log (agent_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_event_occurred
    ON agent_audit_log (event_type, occurred_at DESC);

REVOKE UPDATE, DELETE, TRUNCATE ON agent_audit_log FROM PUBLIC;
