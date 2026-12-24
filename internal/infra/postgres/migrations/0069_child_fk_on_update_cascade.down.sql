-- Reverte 0069: recria as 4 FKs compostas apenas com ON DELETE CASCADE
-- (estado pre-0069, isto e, como ficaram em 0064/0068).

ALTER TABLE kb_criteria DROP CONSTRAINT IF EXISTS kb_criteria_card_fkey;
ALTER TABLE kb_criteria ADD CONSTRAINT kb_criteria_card_fkey
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE;

ALTER TABLE kb_gates DROP CONSTRAINT IF EXISTS kb_gates_card_fkey;
ALTER TABLE kb_gates ADD CONSTRAINT kb_gates_card_fkey
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE;

ALTER TABLE kb_dependencies DROP CONSTRAINT IF EXISTS kb_dependencies_card_fkey;
ALTER TABLE kb_dependencies ADD CONSTRAINT kb_dependencies_card_fkey
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE;

ALTER TABLE card_task_contracts DROP CONSTRAINT IF EXISTS card_task_contracts_task_fkey;
ALTER TABLE card_task_contracts ADD CONSTRAINT card_task_contracts_task_fkey
    FOREIGN KEY (task_id, workspace_id) REFERENCES card_tasks(id, workspace_id) ON DELETE CASCADE;
