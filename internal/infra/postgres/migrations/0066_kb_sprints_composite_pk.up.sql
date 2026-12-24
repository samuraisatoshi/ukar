-- 0066_kb_sprints_composite_pk (EP-074 / CD-740): kb_sprints PK (id)->(id, workspace_id),
-- eliminando colisao cross-workspace de SP-N e o upsert cego (SaveSprint ON CONFLICT (id)).
-- Unica FK real para kb_sprints e kb_cards.sprint_id (kb_cards_sprint_id_fkey, ON DELETE
-- SET NULL). Por decisao (preservar atribuicao cross-workspace do 0060/CD-734) ela e
-- DROPADA: sprint_id vira coluna soft. PK composto sozinho resolve colisao/leak.
-- Sem tabela-filha p/ backfill; IDs de sprint sao user-provided (sem auto-sequencia).

ALTER TABLE kb_cards DROP CONSTRAINT IF EXISTS kb_cards_sprint_id_fkey;

ALTER TABLE kb_sprints DROP CONSTRAINT IF EXISTS kb_sprints_pkey;
ALTER TABLE kb_sprints ADD CONSTRAINT kb_sprints_pkey PRIMARY KEY (id, workspace_id);
