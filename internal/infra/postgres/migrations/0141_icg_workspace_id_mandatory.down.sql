-- Reverte CD-ICG-WORKSPACE-ID-MANDATORY: volta as chaves single-column e as
-- FKs legadas de env->icg_env_workspace(env). Nao reverte o backfill (dados
-- corretos permanecem corretos); so desfaz a estrutura de chaves.

DROP INDEX IF EXISTS icg_entity_events_workspace_edge_idx;
DROP INDEX IF EXISTS icg_entity_events_workspace_entity_idx;
DROP INDEX IF EXISTS icg_compliance_runs_workspace_idx;

ALTER TABLE icg_env_workspace   DROP CONSTRAINT icg_env_workspace_workspace_id_not_empty;
ALTER TABLE icg_entity_events   DROP CONSTRAINT icg_entity_events_workspace_id_not_empty;
ALTER TABLE icg_execution_plans DROP CONSTRAINT icg_execution_plans_workspace_id_not_empty;
ALTER TABLE icg_assessments     DROP CONSTRAINT icg_assessments_workspace_id_not_empty;
ALTER TABLE icg_compliance_runs DROP CONSTRAINT icg_compliance_runs_workspace_id_not_empty;
ALTER TABLE icg_session_markers DROP CONSTRAINT icg_session_markers_workspace_id_not_empty;
ALTER TABLE icg_gates           DROP CONSTRAINT icg_gates_workspace_id_not_empty;
ALTER TABLE icg_edges           DROP CONSTRAINT icg_edges_workspace_id_not_empty;
ALTER TABLE icg_entities        DROP CONSTRAINT icg_entities_workspace_id_not_empty;

ALTER TABLE icg_execution_plans DROP CONSTRAINT icg_execution_plans_pkey;
ALTER TABLE icg_execution_plans ADD PRIMARY KEY (id);

ALTER TABLE icg_assessments DROP CONSTRAINT icg_assessments_pkey;
ALTER TABLE icg_assessments ADD PRIMARY KEY (env);

ALTER TABLE icg_session_markers DROP CONSTRAINT icg_session_markers_pkey;
ALTER TABLE icg_session_markers ADD PRIMARY KEY (session_id, env);

ALTER TABLE icg_gates DROP CONSTRAINT icg_gates_pkey;
ALTER TABLE icg_gates ADD PRIMARY KEY (env);

-- Ordem: todas as FKs/PK que dependem do indice composto de icg_entities
-- precisam cair ANTES de restaurar a PK(id) single-column de icg_entities
-- (icg_edges.from_id/to_id e a self-FK parent_id dependem dela).
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_workspace_from_to_relation_key;
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_to_id_fkey;
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_from_id_fkey;
ALTER TABLE icg_edges DROP CONSTRAINT icg_edges_pkey;
ALTER TABLE icg_entities DROP CONSTRAINT icg_entities_parent_id_fkey;
ALTER TABLE icg_entities DROP CONSTRAINT icg_entities_pkey;

ALTER TABLE icg_entities ADD PRIMARY KEY (id);
ALTER TABLE icg_entities ADD CONSTRAINT icg_entities_parent_id_fkey
    FOREIGN KEY (parent_id) REFERENCES icg_entities(id) ON DELETE SET NULL;

ALTER TABLE icg_edges ADD PRIMARY KEY (id);
ALTER TABLE icg_edges ADD CONSTRAINT icg_edges_from_id_fkey
    FOREIGN KEY (from_id) REFERENCES icg_entities(id) ON DELETE CASCADE;
ALTER TABLE icg_edges ADD CONSTRAINT icg_edges_to_id_fkey
    FOREIGN KEY (to_id) REFERENCES icg_entities(id) ON DELETE CASCADE;
ALTER TABLE icg_edges ADD CONSTRAINT icg_edges_from_id_to_id_relation_type_key
    UNIQUE (from_id, to_id, relation_type);

-- icg_env_workspace precisa voltar a PK(env) ANTES das FKs abaixo (uma FK
-- single-column exige UNIQUE/PK exatamente em (env)). Isso falha alto se,
-- enquanto a migracao estava para cima, um segundo workspace reivindicou um
-- env ja usado por outro — exatamente o caso que o modelo aprovado passou a
-- permitir; reverter nesse cenario exige resolver a duplicata manualmente.
ALTER TABLE icg_env_workspace DROP CONSTRAINT icg_env_workspace_pkey;
ALTER TABLE icg_env_workspace ADD PRIMARY KEY (env);

ALTER TABLE icg_assessments     ADD CONSTRAINT fk_icg_assessments_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env);
ALTER TABLE icg_compliance_runs ADD CONSTRAINT fk_icg_compliance_runs_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env);
ALTER TABLE icg_session_markers ADD CONSTRAINT fk_icg_session_markers_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env);
ALTER TABLE icg_gates           ADD CONSTRAINT fk_icg_gates_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env);
ALTER TABLE icg_entities        ADD CONSTRAINT fk_icg_entities_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env);

ALTER TABLE icg_entity_events   ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_execution_plans ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_assessments     ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_compliance_runs ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_session_markers ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_gates           ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_edges           ALTER COLUMN workspace_id DROP NOT NULL;
ALTER TABLE icg_entities        ALTER COLUMN workspace_id DROP NOT NULL;
