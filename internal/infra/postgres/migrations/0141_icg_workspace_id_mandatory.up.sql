-- CD-ICG-WORKSPACE-ID-MANDATORY: workspace_id vira fail-closed em todo o
-- dominio ICG — NOT NULL + chaves compostas (workspace_id, <chave natural>)
-- nas tabelas keyed por entidade/ambiente, substituindo o modelo legado de
-- "1 workspace por env" (PK/FK em icg_env_workspace(env) sozinho) pelo
-- modelo aprovado: pares (workspace_id, env) independentes — dois workspaces
-- podem reivindicar o mesmo nome de env sem colidir (ver service.go
-- LinkEnvWorkspace e icg_gate_store.go SetEnvWorkspace).
--
-- Catalogos globais (icg_entity_types, icg_relation_types, icg_templates,
-- icg_policies) permanecem fora de escopo — compartilhados entre workspaces.

-- ---------------------------------------------------------------------------
-- 1. Backfill idempotente (reaplica 0140 — o binario antigo do ukar-core
--    continuou inserindo linhas com workspace_id NULL entre 0140 e este
--    deploy, ex. a entidade de teste cd-icg-sa-test) + um join adicional
--    por entidade (from_id/to_id literal) para eventos de edge cuja aresta
--    original ja foi apagada, onde o join por icg_edges não resolve mais.
-- ---------------------------------------------------------------------------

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

UPDATE icg_edges ed
SET workspace_id = fe.workspace_id
FROM icg_entities fe
WHERE ed.from_id = fe.id AND ed.workspace_id IS NULL AND fe.workspace_id IS NOT NULL;

UPDATE icg_entity_events ev
SET workspace_id = en.workspace_id
FROM icg_entities en
WHERE ev.entity_id = en.id AND ev.workspace_id IS NULL AND en.workspace_id IS NOT NULL;

UPDATE icg_entity_events ev
SET workspace_id = ed.workspace_id
FROM icg_edges ed
WHERE ev.edge_id = ed.id AND ev.workspace_id IS NULL AND ed.workspace_id IS NOT NULL;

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

-- Fallback adicional (CD-ICG-WORKSPACE-ID-MANDATORY): para eventos de edge
-- cuja aresta original ja foi apagada (0136_icg_fix_protected_by_relation
-- removeu arestas "protected-by" antigas) o join acima por icg_edges falha,
-- e o split_part por ':' tambem falha quando from_id usa convencao com
-- hifen (ex. "qa-lb-backend") em vez de "env:type:name". Resolve direto pela
-- entidade de origem, que sobrevive independente da aresta.
UPDATE icg_entity_events ev
SET workspace_id = fe.workspace_id
FROM icg_entities fe
WHERE ev.workspace_id IS NULL AND ev.edge_id IS NOT NULL
  AND fe.id = COALESCE(ev.after, ev.before) ->> 'from_id';

-- ---------------------------------------------------------------------------
-- 2. NOT NULL fail-closed. Cada ALTER falha alto e claro (erro padrao do
--    Postgres "column contains null values") se o backfill acima deixou
--    alguma linha sem mapeamento — nao ha fallback silencioso.
-- ---------------------------------------------------------------------------

ALTER TABLE icg_entities        ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_edges           ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_gates           ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_session_markers ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_compliance_runs ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_assessments     ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_execution_plans ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_entity_events   ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE icg_env_workspace   ALTER COLUMN workspace_id SET NOT NULL;

-- NOT NULL sozinho deixa passar '' (nao e NULL) — exatamente o valor que uma
-- resolucao de workspace sem header/body produziria depois que resolveWorkspace
-- (icghttp) parou de cair pro bootWS. Defesa em profundidade contra qualquer
-- caminho em Go que ainda nao valide explicitamente (requireWorkspaceID em
-- internal/app/icg/service.go cobre os pontos de entrada conhecidos; isto
-- cobre qualquer INSERT/UPDATE direto que escape dele).
ALTER TABLE icg_entities        ADD CONSTRAINT icg_entities_workspace_id_not_empty        CHECK (workspace_id <> '');
ALTER TABLE icg_edges           ADD CONSTRAINT icg_edges_workspace_id_not_empty           CHECK (workspace_id <> '');
ALTER TABLE icg_gates           ADD CONSTRAINT icg_gates_workspace_id_not_empty           CHECK (workspace_id <> '');
ALTER TABLE icg_session_markers ADD CONSTRAINT icg_session_markers_workspace_id_not_empty CHECK (workspace_id <> '');
ALTER TABLE icg_compliance_runs ADD CONSTRAINT icg_compliance_runs_workspace_id_not_empty CHECK (workspace_id <> '');
ALTER TABLE icg_assessments     ADD CONSTRAINT icg_assessments_workspace_id_not_empty     CHECK (workspace_id <> '');
ALTER TABLE icg_execution_plans ADD CONSTRAINT icg_execution_plans_workspace_id_not_empty CHECK (workspace_id <> '');
ALTER TABLE icg_entity_events   ADD CONSTRAINT icg_entity_events_workspace_id_not_empty   CHECK (workspace_id <> '');
ALTER TABLE icg_env_workspace   ADD CONSTRAINT icg_env_workspace_workspace_id_not_empty   CHECK (workspace_id <> '');

-- ---------------------------------------------------------------------------
-- 3. Drop das FKs de env->icg_env_workspace(env): essas FKs assumiam que
--    env sozinho e unico em icg_env_workspace (o modelo de "1 workspace por
--    env" explicitamente rejeitado pelo usuario). Precisam cair ANTES do
--    re-key do passo 4 — o indice de PK(env) que elas referenciam vai ser
--    substituido. Nenhuma e substituida por uma FK composta (workspace_id,
--    env): isso criaria um requisito novo e nao coberto pelo Go hoje (toda
--    entidade/gate/assessment exigiria um icg.env-workspace-link previo),
--    fora do escopo deste card.
-- ---------------------------------------------------------------------------

ALTER TABLE icg_entities        DROP CONSTRAINT IF EXISTS fk_icg_entities_env;
ALTER TABLE icg_gates           DROP CONSTRAINT IF EXISTS fk_icg_gates_env;
ALTER TABLE icg_session_markers DROP CONSTRAINT IF EXISTS fk_icg_session_markers_env;
ALTER TABLE icg_compliance_runs DROP CONSTRAINT IF EXISTS fk_icg_compliance_runs_env;
ALTER TABLE icg_assessments     DROP CONSTRAINT IF EXISTS fk_icg_assessments_env;

-- ---------------------------------------------------------------------------
-- 4. icg_env_workspace: re-key de PK(env) para PK(workspace_id, env) — o
--    core do modelo aprovado. "ON CONFLICT (workspace_id, env) DO NOTHING"
--    (icg_gate_store.go SetEnvWorkspace) exige essa chave composta.
-- ---------------------------------------------------------------------------

ALTER TABLE icg_env_workspace DROP CONSTRAINT icg_env_workspace_pkey;
ALTER TABLE icg_env_workspace ADD PRIMARY KEY (workspace_id, env);

-- ---------------------------------------------------------------------------
-- 5. icg_entities/icg_edges: PK(id) -> PK(workspace_id, id) nas duas, com as
--    FKs correspondentes viradas para a forma composta. Ordem importa: as
--    FKs de icg_edges (from_id/to_id) e a self-FK de icg_entities
--    (parent_id) dependem do indice da PK antiga de icg_entities — todas
--    precisam cair ANTES de trocar essa PK. id deixa de ser unico isolado em
--    ambas as tabelas: dois workspaces podem registrar o mesmo
--    "env:type:name" (entities) ou colidir num id de aresta (edges). UNIQUE
--    de icg_edges vira (workspace_id, from_id, to_id, relation_type), o alvo
--    exato do "ON CONFLICT" em icg_edge_store.go UpsertEdge.
-- ---------------------------------------------------------------------------

ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_from_id_fkey;
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_to_id_fkey;
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_from_id_to_id_relation_type_key;
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_pkey;
ALTER TABLE icg_entities DROP CONSTRAINT icg_entities_parent_id_fkey;
ALTER TABLE icg_entities DROP CONSTRAINT icg_entities_pkey;

ALTER TABLE icg_entities ADD PRIMARY KEY (workspace_id, id);
-- "ON DELETE SET NULL" sozinho, numa FK composta, zera TODAS as colunas
-- referenciadoras — inclusive workspace_id, violando o NOT NULL do passo 2
-- assim que qualquer entidade com filhos for deletada. A forma com lista de
-- colunas (PG 15+) restringe o SET NULL só a parent_id.
ALTER TABLE icg_entities ADD CONSTRAINT icg_entities_parent_id_fkey
    FOREIGN KEY (workspace_id, parent_id) REFERENCES icg_entities(workspace_id, id) ON DELETE SET NULL (parent_id);

ALTER TABLE icg_edges ADD PRIMARY KEY (workspace_id, id);
ALTER TABLE icg_edges ADD CONSTRAINT icg_edges_from_id_fkey
    FOREIGN KEY (workspace_id, from_id) REFERENCES icg_entities(workspace_id, id) ON DELETE CASCADE;
ALTER TABLE icg_edges ADD CONSTRAINT icg_edges_to_id_fkey
    FOREIGN KEY (workspace_id, to_id) REFERENCES icg_entities(workspace_id, id) ON DELETE CASCADE;
ALTER TABLE icg_edges ADD CONSTRAINT icg_edges_workspace_from_to_relation_key
    UNIQUE (workspace_id, from_id, to_id, relation_type);

-- ---------------------------------------------------------------------------
-- 6. icg_gates: PK(env) -> PK(workspace_id, env).
-- ---------------------------------------------------------------------------

ALTER TABLE icg_gates DROP CONSTRAINT icg_gates_pkey;
ALTER TABLE icg_gates ADD PRIMARY KEY (workspace_id, env);

-- ---------------------------------------------------------------------------
-- 7. icg_session_markers: PK(session_id, env) -> PK(session_id, workspace_id,
--    env) — chave usada por GetSessionMarker/UpsertSessionMarker.
-- ---------------------------------------------------------------------------

ALTER TABLE icg_session_markers DROP CONSTRAINT icg_session_markers_pkey;
ALTER TABLE icg_session_markers ADD PRIMARY KEY (session_id, workspace_id, env);

-- ---------------------------------------------------------------------------
-- 8. icg_assessments: PK(env) -> PK(workspace_id, env).
-- ---------------------------------------------------------------------------

ALTER TABLE icg_assessments DROP CONSTRAINT icg_assessments_pkey;
ALTER TABLE icg_assessments ADD PRIMARY KEY (workspace_id, env);

-- ---------------------------------------------------------------------------
-- 9. icg_execution_plans: PK(id) -> PK(workspace_id, id). id e derivado de
--     scope+env (icg.ExecutionPlanID), sem workspace_id embutido — sem essa
--     troca, dois workspaces usando o mesmo scope+env colidiriam no INSERT.
-- ---------------------------------------------------------------------------

ALTER TABLE icg_execution_plans DROP CONSTRAINT icg_execution_plans_pkey;
ALTER TABLE icg_execution_plans ADD PRIMARY KEY (workspace_id, id);

-- icg_compliance_runs e icg_entity_events mantêm PK(id) (identificadores
-- globais sem risco de colisao natural entre workspaces) — so ganharam
-- NOT NULL no passo 2.

CREATE INDEX IF NOT EXISTS icg_compliance_runs_workspace_idx ON icg_compliance_runs(workspace_id);

-- icg_entity_events: o padrão real de leitura (icg_events_store.go listBy) e
-- "workspace_id = $1 AND entity_id|edge_id = $2 ORDER BY occurred_at DESC
-- LIMIT $3" — um indice so em workspace_id nao serve esse padrao tao bem
-- quanto um composto que ja cobre a ordenacao.
CREATE INDEX IF NOT EXISTS icg_entity_events_workspace_entity_idx
    ON icg_entity_events(workspace_id, entity_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS icg_entity_events_workspace_edge_idx
    ON icg_entity_events(workspace_id, edge_id, occurred_at DESC);
