ALTER TABLE icg_entities DROP CONSTRAINT IF EXISTS icg_entities_workspace_type_env_name_key;
ALTER TABLE icg_entities ADD CONSTRAINT icg_entities_type_id_env_name_key
    UNIQUE (type_id, env, name);

DROP INDEX IF EXISTS icg_entities_workspace_idx;
DROP INDEX IF EXISTS icg_edges_workspace_idx;

ALTER TABLE icg_entities        DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_gates           DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_session_markers DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_compliance_runs DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_assessments     DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_execution_plans DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_edges           DROP COLUMN IF EXISTS workspace_id;
ALTER TABLE icg_entity_events   DROP COLUMN IF EXISTS workspace_id;
