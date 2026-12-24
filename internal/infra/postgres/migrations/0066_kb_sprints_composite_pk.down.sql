-- Reverte 0066. Guarda I5: abortar se algum sprint id existir em >1 workspace
-- (restaurar PK global (id) perderia/colidiria dados).
DO $$
DECLARE dup_count INT;
BEGIN
    SELECT COUNT(*) INTO dup_count FROM (
        SELECT id FROM kb_sprints GROUP BY id HAVING COUNT(DISTINCT workspace_id) > 1
    ) d;
    IF dup_count > 0 THEN
        RAISE EXCEPTION 'cannot downgrade 0066: % sprint id(s) exist in multiple workspaces - restoring global PK (id) would lose data', dup_count;
    END IF;
END $$;

ALTER TABLE kb_sprints DROP CONSTRAINT IF EXISTS kb_sprints_pkey;
ALTER TABLE kb_sprints ADD CONSTRAINT kb_sprints_pkey PRIMARY KEY (id);

-- Restaura a FK simples kb_cards.sprint_id -> kb_sprints(id) (nome original do 0060).
ALTER TABLE kb_cards
    ADD CONSTRAINT kb_cards_sprint_id_fkey
    FOREIGN KEY (sprint_id) REFERENCES kb_sprints(id) ON DELETE SET NULL;
