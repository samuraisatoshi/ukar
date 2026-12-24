-- CD-ICG-SCHEMA-WORKSPACE-ID: adiciona workspace_id (namespace por workspace,
-- padrao EP-074) as tabelas ICG keyed por entidade/ambiente. Aditiva e
-- idempotente: nullable nesta fase, NOT NULL fail-closed fica para
-- CD-ICG-WORKSPACE-ID-MANDATORY apos confirmar 100% de backfill em producao.
--
-- Catalogos globais (icg_entity_types, icg_relation_types, icg_templates,
-- icg_policies) ficam fora deste escopo por design — sao compartilhados entre
-- workspaces; o conteudo inseguro de um template especifico e corrigido por
-- CD-ICG-CLOUDRUNJOB-HARDCODED-SA, nao pelo escopo de workspace.

ALTER TABLE icg_entities        ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_gates           ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_session_markers ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_compliance_runs ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_assessments     ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_execution_plans ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_edges           ADD COLUMN IF NOT EXISTS workspace_id TEXT;
ALTER TABLE icg_entity_events   ADD COLUMN IF NOT EXISTS workspace_id TEXT;

-- Backfill: tabelas com env proprio resolvem workspace_id via icg_env_workspace
-- (ja populada: dev/prod/qa/smoke-ep115 -> acme-api, ukar-error-reporting ->
-- UKAR). UPDATE idempotente — reaplicar nao muda nada em
-- linhas ja preenchidas porque o WHERE exige workspace_id IS NULL.
UPDATE icg_entities e
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE e.env = w.env AND e.workspace_id IS NULL;

UPDATE icg_gates g
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE g.env = w.env AND g.workspace_id IS NULL;

UPDATE icg_session_markers s
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE s.env = w.env AND s.workspace_id IS NULL;

UPDATE icg_compliance_runs c
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE c.env = w.env AND c.workspace_id IS NULL;

UPDATE icg_assessments a
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE a.env = w.env AND a.workspace_id IS NULL;

UPDATE icg_execution_plans p
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE p.env = w.env AND p.workspace_id IS NULL;

-- icg_edges nao tem env proprio — herda do entity de origem (from_id). Uma
-- aresta so pode ligar entidades do mesmo workspace; from_id e to_id
-- pertencerem a workspaces diferentes e um dado invalido fora do escopo
-- desta migracao de backfill (fica para auditoria manual se aparecer).
UPDATE icg_edges ed
SET workspace_id = fe.workspace_id
FROM icg_entities fe
WHERE ed.from_id = fe.id AND ed.workspace_id IS NULL AND fe.workspace_id IS NOT NULL;

-- icg_entity_events referencia entity_id OU edge_id (nunca os dois) — herda
-- workspace_id de qualquer um dos dois que estiver presente.
UPDATE icg_entity_events ev
SET workspace_id = en.workspace_id
FROM icg_entities en
WHERE ev.entity_id = en.id AND ev.workspace_id IS NULL AND en.workspace_id IS NOT NULL;

UPDATE icg_entity_events ev
SET workspace_id = ed.workspace_id
FROM icg_edges ed
WHERE ev.edge_id = ed.id AND ev.workspace_id IS NULL AND ed.workspace_id IS NOT NULL;

-- Fallback para eventos orfaos (entity_id/edge_id ja deletado, sem join
-- possivel): before/after JSONB preserva o 'env' da entidade na hora do
-- evento (edge events preservam from_id, cujo prefixo e o proprio env —
-- convencao "env:type:name" usada em todo ID do dominio ICG).
UPDATE icg_entity_events ev
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE ev.workspace_id IS NULL AND ev.entity_id IS NOT NULL
  AND w.env = COALESCE(ev.after, ev.before) ->> 'env';

UPDATE icg_entity_events ev
SET workspace_id = w.workspace_id
FROM icg_env_workspace w
WHERE ev.workspace_id IS NULL AND ev.edge_id IS NOT NULL
  AND w.env = split_part(COALESCE(ev.after, ev.before) ->> 'from_id', ':', 1);

-- UNIQUE(type_id, env, name) permitia colisao de nome entre workspaces que
-- viessem a compartilhar o mesmo nome de env. Workspace_id ainda nullable
-- nesta fase (NULLs nao colidem entre si em UNIQUE do Postgres), portanto
-- esta troca e segura mesmo antes do backfill estar 100% completo.
ALTER TABLE icg_entities DROP CONSTRAINT IF EXISTS icg_entities_type_id_env_name_key;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'icg_entities_workspace_type_env_name_key'
    ) THEN
        ALTER TABLE icg_entities ADD CONSTRAINT icg_entities_workspace_type_env_name_key
            UNIQUE (workspace_id, type_id, env, name);
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS icg_entities_workspace_idx ON icg_entities(workspace_id);
CREATE INDEX IF NOT EXISTS icg_edges_workspace_idx ON icg_edges(workspace_id);
