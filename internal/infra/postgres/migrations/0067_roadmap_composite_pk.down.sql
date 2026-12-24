-- Reverte 0067. Guarda I5 p/ cada tabela: abortar se algum id existir em >1
-- workspace (restaurar PK global (id) perderia/colidiria dados).
DO $$
DECLARE dup_count INT;
BEGIN
    SELECT COUNT(*) INTO dup_count FROM (
        SELECT id FROM roadmap_items GROUP BY id HAVING COUNT(DISTINCT workspace_id) > 1
    ) d;
    IF dup_count > 0 THEN
        RAISE EXCEPTION 'cannot downgrade 0067: % roadmap_item id(s) exist in multiple workspaces', dup_count;
    END IF;
    SELECT COUNT(*) INTO dup_count FROM (
        SELECT id FROM releases GROUP BY id HAVING COUNT(DISTINCT workspace_id) > 1
    ) d;
    IF dup_count > 0 THEN
        RAISE EXCEPTION 'cannot downgrade 0067: % release id(s) exist in multiple workspaces', dup_count;
    END IF;
END $$;

ALTER TABLE roadmap_items DROP CONSTRAINT IF EXISTS roadmap_items_pkey;
ALTER TABLE roadmap_items ADD CONSTRAINT roadmap_items_pkey PRIMARY KEY (id);

ALTER TABLE releases DROP CONSTRAINT IF EXISTS releases_pkey;
ALTER TABLE releases ADD CONSTRAINT releases_pkey PRIMARY KEY (id);
