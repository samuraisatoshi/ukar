-- 0067_roadmap_composite_pk (EP-074 / CD-742): roadmap_items e releases PK
-- (id)->(id, workspace_id), eliminando colisao cross-workspace e o upsert cego
-- (Save ON CONFLICT (id)). Sem FK real entre as tabelas (release_id, epic_ids,
-- roadmap_item_ids sao soft refs / JSONB) -> sem cascata. Repos passam a
-- workspace-bound no codigo (FindByID/Delete/ListByRelease escopados). IDs sao
-- user-provided (sem auto-sequencia).

ALTER TABLE roadmap_items DROP CONSTRAINT IF EXISTS roadmap_items_pkey;
ALTER TABLE roadmap_items ADD CONSTRAINT roadmap_items_pkey PRIMARY KEY (id, workspace_id);

ALTER TABLE releases DROP CONSTRAINT IF EXISTS releases_pkey;
ALTER TABLE releases ADD CONSTRAINT releases_pkey PRIMARY KEY (id, workspace_id);
