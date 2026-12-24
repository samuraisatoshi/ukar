-- 0012_kb_criteria: ordered acceptance criteria per card. position is the
-- 0-based ordinal used by MeetCriterion. Rows cascade-delete with their card.
CREATE TABLE IF NOT EXISTS kb_criteria (
    card_id     TEXT NOT NULL REFERENCES kb_cards(id) ON DELETE CASCADE,
    position    INT NOT NULL,
    description TEXT NOT NULL,
    met         BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (card_id, position)
);
