-- 0093 (EP-113 W1): icg_entity_events — immutable audit trail of ICG mutations.
CREATE TABLE IF NOT EXISTS icg_entity_events (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_id   TEXT,
    edge_id     TEXT,
    op          TEXT NOT NULL CHECK (op IN ('created', 'updated', 'deleted')),
    before      JSONB,
    after       JSONB,
    actor       TEXT NOT NULL DEFAULT '',
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_icg_entity_events_entity
    ON icg_entity_events (entity_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_icg_entity_events_edge
    ON icg_entity_events (edge_id, occurred_at DESC);
