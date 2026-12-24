CREATE TABLE IF NOT EXISTS agent_tasks (
    id          TEXT PRIMARY KEY,
    agent_id    TEXT NOT NULL REFERENCES agent_profiles(id) ON DELETE CASCADE,
    instance_id TEXT,
    status      TEXT NOT NULL DEFAULT 'submitted',
    history     JSONB NOT NULL DEFAULT '[]',
    artifacts   JSONB NOT NULL DEFAULT '[]',
    error_msg   TEXT,
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_agent_tasks_agent_status ON agent_tasks(agent_id, status);
CREATE INDEX idx_agent_tasks_status ON agent_tasks(status);
