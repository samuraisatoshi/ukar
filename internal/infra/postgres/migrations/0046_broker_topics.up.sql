-- 0046: Broker topic configurations (CD-338).
-- Persists TopicConfig per topic so the EventBus can restore registered topics after restart.
-- Messages are in-memory only; topic config is the persistent state here.

CREATE TABLE IF NOT EXISTS broker_topics (
    id                TEXT        NOT NULL PRIMARY KEY,
    workspace_id      TEXT        NOT NULL,
    status            TEXT        NOT NULL DEFAULT 'active'
                                  CHECK (status IN ('active', 'inactive')),
    replay_window_ns  BIGINT      NOT NULL DEFAULT 0,   -- time.Duration in nanoseconds
    max_payload_bytes INTEGER     NOT NULL DEFAULT 0,   -- 0 = unlimited
    dlq_depth_limit   INTEGER     NOT NULL DEFAULT 0,   -- 0 = unlimited
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_broker_topics_workspace
    ON broker_topics (workspace_id, status);
