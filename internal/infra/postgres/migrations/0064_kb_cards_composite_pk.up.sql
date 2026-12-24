-- 0064_kb_cards_composite_pk (EP-074 / CD-738): muda o PK de kb_cards de (id)
-- GLOBAL para (id, workspace_id) COMPOSTO — elimina a colisao cross-workspace e o
-- upsert cego (SaveCard ON CONFLICT (id) sobrescrevia o card homonimo de outra ws).
-- As 3 filhas com FK real para kb_cards(id) ON DELETE CASCADE — kb_criteria,
-- kb_gates, kb_dependencies (esta cobre depends_on E blocks/links) — ganham coluna
-- workspace_id (backfill via card pai), PK recomposto incluindo workspace_id e FK
-- composto. card_tasks/card_task_contracts/side_tasks (sem FK; o PG nao as quebra)
-- ficam no CD-741.
--
-- Invariantes (gate sdd-tla, scope doc CD-738): I1 nao-perda, I2 identidade
-- (id,workspace_id), I3 integridade referencial composta, I4 sem upsert cross-ws,
-- I5 reversibilidade guardada (ver .down.sql).
--
-- Ordem determinística: filhas add col -> backfill -> not null; drop FKs antigos;
-- drop PK kb_cards; PK composto kb_cards; recompor PKs filhas; FK composto; reseed.

-- 1. Coluna workspace_id nas filhas (nullable ate o backfill).
ALTER TABLE kb_criteria     ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE kb_gates        ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE kb_dependencies ADD COLUMN IF NOT EXISTS workspace_id TEXT;

-- 2. Backfill a partir do card pai. Neste ponto kb_cards.id ainda e unico
--    globalmente, entao o join por card_id e inequívoco.
UPDATE kb_criteria c     SET workspace_id = k.workspace_id FROM kb_cards k WHERE k.id = c.card_id AND c.workspace_id IS NULL;
UPDATE kb_gates g        SET workspace_id = k.workspace_id FROM kb_cards k WHERE k.id = g.card_id AND g.workspace_id IS NULL;
UPDATE kb_dependencies d SET workspace_id = k.workspace_id FROM kb_cards k WHERE k.id = d.card_id AND d.workspace_id IS NULL;

-- 3. NOT NULL apos backfill (a CASCADE FK garante que nao havia orfaos).
ALTER TABLE kb_criteria     ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE kb_gates        ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE kb_dependencies ALTER COLUMN workspace_id SET NOT NULL;

-- 4. Drop dos FKs antigos (auto-nomeados <tabela>_card_id_fkey pelo REFERENCES inline).
ALTER TABLE kb_criteria     DROP CONSTRAINT IF EXISTS kb_criteria_card_id_fkey;
ALTER TABLE kb_gates        DROP CONSTRAINT IF EXISTS kb_gates_card_id_fkey;
ALTER TABLE kb_dependencies DROP CONSTRAINT IF EXISTS kb_dependencies_card_id_fkey;

-- 5. PK composto em kb_cards.
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_pkey;
ALTER TABLE kb_cards ADD CONSTRAINT kb_cards_pkey PRIMARY KEY (id, workspace_id);

-- 6. Recompor as PKs das filhas incluindo workspace_id (mesmo card_id+chave pode
--    coexistir em workspaces distintas sem colisao de PK).
ALTER TABLE kb_criteria     DROP CONSTRAINT IF EXISTS kb_criteria_pkey;
ALTER TABLE kb_criteria     ADD CONSTRAINT kb_criteria_pkey PRIMARY KEY (workspace_id, card_id, position);
ALTER TABLE kb_gates        DROP CONSTRAINT IF EXISTS kb_gates_pkey;
ALTER TABLE kb_gates        ADD CONSTRAINT kb_gates_pkey PRIMARY KEY (workspace_id, card_id, phase, name);
ALTER TABLE kb_dependencies DROP CONSTRAINT IF EXISTS kb_dependencies_pkey;
ALTER TABLE kb_dependencies ADD CONSTRAINT kb_dependencies_pkey PRIMARY KEY (workspace_id, card_id, target_id, relation);

-- 7. FK composto p/ kb_cards(id, workspace_id). Todo (card_id, workspace_id) filho
--    referencia exatamente o card pai (backfill garante a correspondencia).
ALTER TABLE kb_criteria     ADD CONSTRAINT kb_criteria_card_fkey     FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE;
ALTER TABLE kb_gates        ADD CONSTRAINT kb_gates_card_fkey        FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE;
ALTER TABLE kb_dependencies ADD CONSTRAINT kb_dependencies_card_fkey FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id) ON DELETE CASCADE;

-- 8. Reseed denso das sequencias por-workspace (substitui as bandas stopgap do 0063):
--    next_val = max(CD-N da propria workspace) + 1. Agora collision-free pois o PK
--    e composto. Workspaces sem cards mantem o next_val atual.
UPDATE workspace_sequences s
SET next_val = sub.mx + 1
FROM (
    SELECT workspace_id, MAX(CAST(SPLIT_PART(id, '-', 2) AS BIGINT)) AS mx
    FROM kb_cards WHERE id ~ '^CD-[0-9]+$'
    GROUP BY workspace_id
) sub
WHERE s.workspace_id = sub.workspace_id;
