-- Reverte 0065. Guarda I5: abortar se algum epic id existir em >1 workspace
-- (restaurar PK global (id) perderia/colidiria dados).
DO $$
DECLARE dup_count INT;
BEGIN
    SELECT COUNT(*) INTO dup_count FROM (
        SELECT id FROM kb_epics GROUP BY id HAVING COUNT(DISTINCT workspace_id) > 1
    ) d;
    IF dup_count > 0 THEN
        RAISE EXCEPTION 'cannot downgrade 0065: % epic id(s) exist in multiple workspaces - restoring global PK (id) would lose data', dup_count;
    END IF;
END $$;

ALTER TABLE kb_epics DROP CONSTRAINT IF EXISTS kb_epics_pkey;
ALTER TABLE kb_epics ADD CONSTRAINT kb_epics_pkey PRIMARY KEY (id);

-- Restaura a FK simples kb_cards.epic_id -> kb_epics(id) (nome original do 0060).
ALTER TABLE kb_cards
    ADD CONSTRAINT kb_cards_epic_id_fkey
    FOREIGN KEY (epic_id) REFERENCES kb_epics(id) ON DELETE SET NULL;
