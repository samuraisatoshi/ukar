-- Reverte 0064. GUARDA (invariante I5): se algum id existir em >1 workspace,
-- ABORTAR — restaurar o PK global (id) colidiria/perderia dados. Esse e o sinal
-- honesto de que a base ja explora namespaces por-workspace e nao pode regredir.
DO $$
DECLARE dup_count INT;
BEGIN
    SELECT COUNT(*) INTO dup_count FROM (
        SELECT id FROM kb_cards GROUP BY id HAVING COUNT(DISTINCT workspace_id) > 1
    ) d;
    IF dup_count > 0 THEN
        RAISE EXCEPTION 'cannot downgrade 0064: % card id(s) exist in multiple workspaces - restoring global PK (id) would lose data', dup_count;
    END IF;
END $$;

-- Drop dos FK/PK compostos das filhas.
ALTER TABLE kb_criteria     DROP CONSTRAINT IF EXISTS kb_criteria_card_fkey;
ALTER TABLE kb_gates        DROP CONSTRAINT IF EXISTS kb_gates_card_fkey;
ALTER TABLE kb_dependencies DROP CONSTRAINT IF EXISTS kb_dependencies_card_fkey;

ALTER TABLE kb_criteria     DROP CONSTRAINT IF EXISTS kb_criteria_pkey;
ALTER TABLE kb_criteria     ADD CONSTRAINT kb_criteria_pkey PRIMARY KEY (card_id, position);
ALTER TABLE kb_gates        DROP CONSTRAINT IF EXISTS kb_gates_pkey;
ALTER TABLE kb_gates        ADD CONSTRAINT kb_gates_pkey PRIMARY KEY (card_id, phase, name);
ALTER TABLE kb_dependencies DROP CONSTRAINT IF EXISTS kb_dependencies_pkey;
ALTER TABLE kb_dependencies ADD CONSTRAINT kb_dependencies_pkey PRIMARY KEY (card_id, target_id, relation);

-- PK de kb_cards de volta a (id).
ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_pkey;
ALTER TABLE kb_cards ADD CONSTRAINT kb_cards_pkey PRIMARY KEY (id);

-- Restaura os FKs simples REFERENCES kb_cards(id) com os nomes originais.
ALTER TABLE kb_criteria     ADD CONSTRAINT kb_criteria_card_id_fkey     FOREIGN KEY (card_id) REFERENCES kb_cards(id) ON DELETE CASCADE;
ALTER TABLE kb_gates        ADD CONSTRAINT kb_gates_card_id_fkey        FOREIGN KEY (card_id) REFERENCES kb_cards(id) ON DELETE CASCADE;
ALTER TABLE kb_dependencies ADD CONSTRAINT kb_dependencies_card_id_fkey FOREIGN KEY (card_id) REFERENCES kb_cards(id) ON DELETE CASCADE;

-- Drop da coluna workspace_id das filhas.
ALTER TABLE kb_criteria     DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE kb_gates        DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE kb_dependencies DROP COLUMN IF EXISTS workspace_id;

-- O reseed de workspace_sequences (passo 8 do up) nao e revertido: e inofensivo
-- e nao ha como distinguir os valores pre-existentes.
