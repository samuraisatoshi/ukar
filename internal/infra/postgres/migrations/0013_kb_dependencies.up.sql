-- 0013_kb_dependencies: directed relationships between cards. relation is
-- 'depends_on' (card_id waits for target_id) or 'blocks' (card_id blocks
-- target_id). target_id has no hard FK so forward references to not-yet-created
-- cards are allowed (mirrors dm_relations.to_fqn). Rows cascade-delete with the
-- owning card.
CREATE TABLE IF NOT EXISTS kb_dependencies (
    card_id   TEXT NOT NULL REFERENCES kb_cards(id) ON DELETE CASCADE,
    target_id TEXT NOT NULL,
    relation  TEXT NOT NULL CHECK (relation IN ('depends_on', 'blocks')),
    PRIMARY KEY (card_id, target_id, relation)
);

-- Reverse lookups (e.g. "what blocks/depends on this card").
CREATE INDEX IF NOT EXISTS kb_dependencies_target_idx
    ON kb_dependencies (target_id, relation);
