-- 0130_kb_card_artifacts (CD-CARD-ARTIFACT-LEDGER, EP-AGENT-PROFILE-HIERARCHY):
-- traces which files were produced/touched by each card, for maintenance-time
-- context recovery and as input to the epic-level adversarial gate.
CREATE TABLE IF NOT EXISTS kb_card_artifacts (
    card_id      TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    epic_id      TEXT NOT NULL DEFAULT '',
    file_path    TEXT NOT NULL,
    recorded_at  TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (card_id, workspace_id, file_path),
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id)
        ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE INDEX IF NOT EXISTS kb_card_artifacts_epic_idx
    ON kb_card_artifacts (epic_id, workspace_id);
