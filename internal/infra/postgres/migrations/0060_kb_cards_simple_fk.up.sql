-- 0060_kb_cards_simple_fk: drop composite (workspace_id, epic/sprint_id) FKs and
-- restore simple single-column FKs so cards in workspace A can reference epics/sprints
-- that live in workspace B (cross-workspace assign pattern).
--
-- Migration 0058 added composite FKs that require epic/sprint to belong to the same
-- workspace as the card. That breaks card-assign-epic/sprint when epics and sprints
-- are managed centrally (default UKAR workspace) while cards belong to project workspaces.

-- Drop the composite FK constraints added by 0058
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS fk_cards_epic_workspace;
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS fk_cards_sprint_workspace;

-- Restore simple FKs (reference by id only, cross-workspace safe)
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
