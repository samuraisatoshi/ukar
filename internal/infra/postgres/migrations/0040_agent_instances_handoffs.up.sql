-- agent_instances: running process records for registered agent profiles
CREATE TABLE IF NOT EXISTS agent_instances (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    profile_id       TEXT        NOT NULL REFERENCES agent_profiles(id) ON DELETE CASCADE,
    endpoint         TEXT        NOT NULL,
    status           TEXT        NOT NULL DEFAULT 'starting'
                                 CHECK (status IN ('starting','healthy','degraded','stopped')),
    current_load     INT         NOT NULL DEFAULT 0 CHECK (current_load >= 0),
    last_heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    registered_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    metadata         JSONB       NOT NULL DEFAULT '{}'
);

-- Partial index: fast FindLeastLoaded over healthy instances
CREATE INDEX IF NOT EXISTS idx_instances_healthy_load
    ON agent_instances (current_load ASC)
    WHERE status = 'healthy';

-- Index: stale-sweep by heartbeat time
CREATE INDEX IF NOT EXISTS idx_instances_heartbeat
    ON agent_instances (last_heartbeat_at);

-- Index: lookup by profile
CREATE INDEX IF NOT EXISTS idx_instances_profile
    ON agent_instances (profile_id);

-- agent_handoffs: work-item delegation requests between agents
CREATE TABLE IF NOT EXISTS agent_handoffs (
    id                 UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    work_item_id       TEXT        NOT NULL,
    source_agent_id    TEXT        REFERENCES agent_profiles(id) ON DELETE SET NULL,
    target_instance_id UUID        NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    instructions       TEXT        NOT NULL DEFAULT '',
    context_snapshot   JSONB       NOT NULL DEFAULT '{}',
    retry_count        INT         NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    status             TEXT        NOT NULL DEFAULT 'pending'
                                   CHECK (status IN ('pending','acknowledged','completed','timeout')),
    sent_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    ack_deadline       TIMESTAMPTZ NOT NULL,
    acked_at           TIMESTAMPTZ,
    completed_at       TIMESTAMPTZ
);

-- Partial index: expired pending handoffs (timeout sweep)
CREATE INDEX IF NOT EXISTS idx_handoffs_pending_deadline
    ON agent_handoffs (ack_deadline ASC)
    WHERE status IN ('pending','acknowledged');

-- Index: all handoffs for a target instance
CREATE INDEX IF NOT EXISTS idx_handoffs_target_instance
    ON agent_handoffs (target_instance_id, status);

-- Index: lookup by work item
CREATE INDEX IF NOT EXISTS idx_handoffs_work_item
    ON agent_handoffs (work_item_id);
