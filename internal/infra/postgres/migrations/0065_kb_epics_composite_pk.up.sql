-- 0065_kb_epics_composite_pk (EP-074 / CD-739): kb_epics PK (id)->(id, workspace_id),
-- eliminando colisao cross-workspace de EP-N e o upsert cego (SaveEpic ON CONFLICT (id)).
-- A unica FK real para kb_epics e kb_cards.epic_id (kb_cards_epic_id_fkey, ON DELETE
-- SET NULL). Por decisao (preservar a atribuicao cross-workspace que o 0060/CD-734
-- habilitou) ela e DROPADA: epic_id vira coluna soft (como roadmap/side_tasks/card_tasks).
-- O PK composto sozinho resolve colisao/leak; a FK era ortogonal (so integridade
-- referencial) e reimpor FK composto proibiria cross-workspace sem beneficio.
-- Sem tabela-filha p/ backfill; IDs de epic sao user-provided (sem auto-sequencia).

ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_epic_id_fkey;

ALTER TABLE kb_epics DROP CONSTRAINT IF EXISTS kb_epics_pkey;
ALTER TABLE kb_epics ADD CONSTRAINT kb_epics_pkey PRIMARY KEY (id, workspace_id);
