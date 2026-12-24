-- 0068_cardtask_composite_pk (EP-074 / CD-741): card_tasks e card_task_contracts
-- ganham workspace_id e PK composto (id/task_id, workspace_id), eliminando colisao
-- cross-workspace de CT-N. A FK card_task_contracts.task_id -> card_tasks(id)
-- (CASCADE) quebra com o PK composto -> recomposta para (task_id, workspace_id).
-- card_id permanece coluna SOFT (sem FK nova p/ kb_cards) por decisao do usuario
-- (o PK composto resolve colisao/leak; FK extra e desnecessaria). IDs sao
-- user-provided (sem auto-sequencia).

-- 1. colunas workspace_id (nullable ate o backfill).
ALTER TABLE card_tasks          ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE card_task_contracts ADD COLUMN IF NOT EXISTS workspace_id TEXT;

-- 2. backfill card_tasks a partir do card pai (card_id ainda inequivoco: verificado
--    0 card_ids em >1 workspace no momento da migracao).
UPDATE card_tasks ct SET workspace_id = k.workspace_id
FROM kb_cards k WHERE k.id = ct.card_id AND ct.workspace_id IS NULL;

-- 3. card_tasks orfaos (card pai ja deletado; historicamente sem FK -> rows vazadas)
--    recebem a workspace boot/default, preservando a linha (sem perda de dados).
--    No-op em bases novas (sem card_tasks).
UPDATE card_tasks SET workspace_id = 'UKAR' WHERE workspace_id IS NULL;

-- 4. backfill contracts a partir do task pai (FK garante que nao ha orfaos).
UPDATE card_task_contracts c SET workspace_id = t.workspace_id
FROM card_tasks t WHERE t.id = c.task_id AND c.workspace_id IS NULL;

-- 5. NOT NULL apos backfill.
ALTER TABLE card_tasks          ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE card_task_contracts ALTER COLUMN workspace_id SET NOT NULL;

-- 6. drop da FK antiga contracts.task_id -> card_tasks(id) (quebra no PK composto).
ALTER TABLE card_task_contracts DROP CONSTRAINT IF EXISTS card_task_contracts_task_id_fkey;

-- 7. PKs compostos.
ALTER TABLE card_tasks DROP CONSTRAINT IF EXISTS card_tasks_pkey;
ALTER TABLE card_tasks ADD CONSTRAINT card_tasks_pkey PRIMARY KEY (id, workspace_id);
ALTER TABLE card_task_contracts DROP CONSTRAINT IF EXISTS card_task_contracts_pkey;
ALTER TABLE card_task_contracts ADD CONSTRAINT card_task_contracts_pkey PRIMARY KEY (task_id, workspace_id);

-- 8. FK composta contracts -> card_tasks (CASCADE preservada).
ALTER TABLE card_task_contracts ADD CONSTRAINT card_task_contracts_task_fkey
    FOREIGN KEY (task_id, workspace_id) REFERENCES card_tasks(id, workspace_id) ON DELETE CASCADE;
