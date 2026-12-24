ALTER TABLE icg_entities DROP CONSTRAINT IF EXISTS fk_icg_entities_env;
ALTER TABLE icg_gates DROP CONSTRAINT IF EXISTS fk_icg_gates_env;
ALTER TABLE icg_session_markers DROP CONSTRAINT IF EXISTS fk_icg_session_markers_env;
ALTER TABLE icg_compliance_runs DROP CONSTRAINT IF EXISTS fk_icg_compliance_runs_env;
ALTER TABLE icg_assessments DROP CONSTRAINT IF EXISTS fk_icg_assessments_env;
