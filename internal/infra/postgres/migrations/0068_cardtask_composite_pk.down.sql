-- Reverte 0068. Guarda I5: abortar se algum card_task id existir em >1 workspace
-- (restaurar PK global (id) perderia/colidiria dados). task_id de contracts espelha
-- o id de card_tasks, entao a mesma guarda cobre ambos.
DO $$
DECLARE dup_count INT;
BEGIN
    SELECT COUNT(*) INTO dup_count FROM (
        SELECT id FROM card_tasks GROUP BY id HAVING COUNT(DISTINCT workspace_id) > 1
    ) d;
    IF dup_count > 0 THEN
        RAISE EXCEPTION 'cannot downgrade 0068: % card_task id(s) exist in multiple workspaces - restoring global PK would lose data', dup_count;
    END IF;
END $$;

ALTER TABLE card_task_contracts DROP CONSTRAINT IF EXISTS card_task_contracts_task_fkey;

ALTER TABLE card_task_contracts DROP CONSTRAINT IF EXISTS card_task_contracts_pkey;
ALTER TABLE card_task_contracts ADD CONSTRAINT card_task_contracts_pkey PRIMARY KEY (task_id);

ALTER TABLE card_tasks DROP CONSTRAINT IF EXISTS card_tasks_pkey;
ALTER TABLE card_tasks ADD CONSTRAINT card_tasks_pkey PRIMARY KEY (id);

-- Restaura a FK simples contracts.task_id -> card_tasks(id) (nome original do 0045).
ALTER TABLE card_task_contracts ADD CONSTRAINT card_task_contracts_task_id_fkey
    FOREIGN KEY (task_id) REFERENCES card_tasks(id) ON DELETE CASCADE;

ALTER TABLE card_tasks          DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE card_task_contracts DROP COLUMN IF EXISTS workspace_id;
