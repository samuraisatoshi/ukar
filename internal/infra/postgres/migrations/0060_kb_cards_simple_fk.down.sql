-- Reverse 0060: restore composite FKs from 0058

ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_epic_id_fkey;
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_sprint_id_fkey;

ALTER TABLE kb_cards
    ADD CONSTRAINT fk_cards_epic_workspace
    FOREIGN KEY (workspace_id, epic_id)
    REFERENCES kb_epics(workspace_id, id)
    ON DELETE SET NULL (epic_id);

ALTER TABLE kb_cards
    ADD CONSTRAINT fk_cards_sprint_workspace
    FOREIGN KEY (workspace_id, sprint_id)
    REFERENCES kb_sprints(workspace_id, id)
    ON DELETE SET NULL (sprint_id);
