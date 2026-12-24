-- 0058_kb_cards_workspace_fk: add composite FKs so kb_cards cannot reference an
-- epic or sprint that belongs to a different workspace.
--
-- Strategy:
--   1. Add UNIQUE(workspace_id, id) to kb_epics / kb_sprints — required for the
--      composite FK to have a valid target (AC3).
--   2. Nullify any existing cross-workspace epic/sprint references so the new FK
--      does not fail on existing data (data_integrity=medium risk from grooming).
--   3. Drop the old single-column FKs (which referenced only by id).
--   4. Add composite FKs using PG 15+ column-list SET NULL syntax so only
--      epic_id / sprint_id are nulled on parent deletion — workspace_id (NOT NULL)
--      is preserved (AC1, AC2).

-- AC3: unique constraints (prerequisite for composite FK target)
ALTER TABLE kb_epics
    ADD CONSTRAINT kb_epics_workspace_id_uniq UNIQUE (workspace_id, id);

ALTER TABLE kb_sprints
    ADD CONSTRAINT kb_sprints_workspace_id_uniq UNIQUE (workspace_id, id);

-- Orphan pre-check: null out cross-workspace references before adding FKs
UPDATE kb_cards
SET epic_id = NULL
WHERE epic_id IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM kb_epics e
      WHERE e.id = kb_cards.epic_id
        AND e.workspace_id = kb_cards.workspace_id
  );

UPDATE kb_cards
SET sprint_id = NULL
WHERE sprint_id IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM kb_sprints s
      WHERE s.id = kb_cards.sprint_id
        AND s.workspace_id = kb_cards.workspace_id
  );

-- Drop old single-column FKs
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_epic_id_fkey;
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_sprint_id_fkey;

-- AC1: composite FK for epic, ON DELETE SET NULL (epic_id only — PG 15+ syntax)
ALTER TABLE kb_cards
    ADD CONSTRAINT fk_cards_epic_workspace
    FOREIGN KEY (workspace_id, epic_id)
    REFERENCES kb_epics(workspace_id, id)
    ON DELETE SET NULL (epic_id);

-- AC2: composite FK for sprint, ON DELETE SET NULL (sprint_id only — PG 15+ syntax)
ALTER TABLE kb_cards
    ADD CONSTRAINT fk_cards_sprint_workspace
    FOREIGN KEY (workspace_id, sprint_id)
    REFERENCES kb_sprints(workspace_id, id)
    ON DELETE SET NULL (sprint_id);
