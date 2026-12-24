-- 0126_kb_cards_origin (CD-SPRINT-VALUE-BINDING): tracks how a card entered
-- its sprint. 'planned' (default) via the normal pre-activation AssignSprint
-- path; 'emergent' stamped by SprintService.Swap, the only path that injects a
-- card into an already-active sprint. Existing rows default to 'planned'
-- (zero-blast-radius — they all went through AssignSprint before this column
-- existed).
ALTER TABLE kb_cards
    ADD COLUMN IF NOT EXISTS origin TEXT NOT NULL DEFAULT 'planned'
        CHECK (origin IN ('planned', 'emergent'));
