-- 0014_kb_gates: quality gates per card/phase. status is pending | passed |
-- failed | skipped. evidence holds the free-form proof supplied on resolution.
-- resolved_at is supplied by the application layer when a gate reaches a
-- terminal status. Rows cascade-delete with their card.
CREATE TABLE IF NOT EXISTS kb_gates (
    card_id     TEXT NOT NULL REFERENCES kb_cards(id) ON DELETE CASCADE,
    phase       TEXT NOT NULL,
    name        TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    evidence    TEXT NOT NULL DEFAULT '',
    resolved_at TIMESTAMPTZ,
    PRIMARY KEY (card_id, phase, name)
);

-- List gates for a card filtered by phase.
CREATE INDEX IF NOT EXISTS kb_gates_card_phase_idx
    ON kb_gates (card_id, phase);
