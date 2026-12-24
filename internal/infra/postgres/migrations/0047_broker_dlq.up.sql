-- 0047: Broker dead-letter queue (CD-338).
-- Append-only: messages that exhausted all delivery attempts are written here.
-- REVOKE UPDATE, DELETE from PUBLIC ensures that insert-only grants cannot mutate
-- or purge entries; hard deletes require a privileged role (e.g. the migration owner).

CREATE TABLE IF NOT EXISTS broker_dlq (
    id          TEXT        NOT NULL PRIMARY KEY,
    topic_id    TEXT        NOT NULL,  -- DLQ topic (e.g. "events.order.dlq")
    msg_id      TEXT        NOT NULL,  -- original message ID
    topic_name  TEXT        NOT NULL,  -- original topic name
    payload     BYTEA       NOT NULL DEFAULT '',
    headers     JSONB       NOT NULL DEFAULT '{}',
    seq         BIGINT      NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    reason      TEXT        NOT NULL,
    attempts    INTEGER     NOT NULL DEFAULT 0,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Enforce append-only semantics for the PUBLIC role.
REVOKE UPDATE, DELETE ON broker_dlq FROM PUBLIC;

CREATE INDEX IF NOT EXISTS idx_broker_dlq_topic
    ON broker_dlq (topic_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_broker_dlq_expires
    ON broker_dlq (expires_at);
