-- 0069_child_fk_on_update_cascade (EP-074 / CD-745): regressao do CD-738/741.
-- As FKs compostas das filhas foram criadas com ON DELETE CASCADE mas SEM
-- ON UPDATE CASCADE. kanban_workspace-reassign faz UPDATE kb_cards SET
-- workspace_id=target (muda parte do PK) -> as filhas seguem apontando o PK
-- antigo -> FK 23503 -> HTTP 500. Recria as 4 FKs com ON UPDATE CASCADE para
-- que o re-stamp de workspace_id propague atomicamente. Sem mudanca de PK,
-- colunas ou dados.

ALTER TABLE kb_criteria DROP CONSTRAINT IF EXISTS kb_criteria_card_fkey;
ALTER TABLE kb_criteria ADD CONSTRAINT kb_criteria_card_fkey
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE kb_gates DROP CONSTRAINT IF EXISTS kb_gates_card_fkey;
ALTER TABLE kb_gates ADD CONSTRAINT kb_gates_card_fkey
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE kb_dependencies DROP CONSTRAINT IF EXISTS kb_dependencies_card_fkey;
ALTER TABLE kb_dependencies ADD CONSTRAINT kb_dependencies_card_fkey
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE card_task_contracts DROP CONSTRAINT IF EXISTS card_task_contracts_task_fkey;
ALTER TABLE card_task_contracts ADD CONSTRAINT card_task_contracts_task_fkey
    FOREIGN KEY (task_id, workspace_id) REFERENCES card_tasks(id, workspace_id) ON DELETE CASCADE ON UPDATE CASCADE;
