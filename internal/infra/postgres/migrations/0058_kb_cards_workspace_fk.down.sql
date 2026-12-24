-- 0058_kb_cards_workspace_fk (down): revert composite FKs, restore original
-- single-column FKs. No data is altered — nullified cross-workspace references
-- from the up migration remain NULL (data is safe). (AC4)

ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS fk_cards_epic_workspace;
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS fk_cards_sprint_workspace;

-- Restore original single-column FKs
ALTER TABLE kb_cards
    ADD CONSTRAINT kb_cards_epic_id_fkey
    FOREIGN KEY (epic_id)
    REFERENCES kb_epics(id)
    ON DELETE SET NULL;

ALTER TABLE kb_cards
    ADD CONSTRAINT kb_cards_sprint_id_fkey
    FOREIGN KEY (sprint_id)
    REFERENCES kb_sprints(id)
    ON DELETE SET NULL;

ALTER TABLE kb_epics  DROP CONSTRAINT IF EXISTS kb_epics_workspace_id_uniq;
ALTER TABLE kb_sprints DROP CONSTRAINT IF EXISTS kb_sprints_workspace_id_uniq;
