-- Referential integrity between every Env-keyed ICG table and the
-- Env→Workspace mapping (icg_env_workspace, 0120) — CD-ICG-ENV-WORKSPACE-FK.
--
-- NOT VALID skips a table scan validating EXISTING rows at ALTER TABLE time,
-- but the constraint is enforced immediately for any NEW insert/update from
-- this point on. Existing rows using an env absent from icg_env_workspace
-- are NOT retroactively checked until VALIDATE CONSTRAINT runs (a separate,
-- deliberate step — see the card's rollout sequence, never bundled here).
ALTER TABLE icg_entities
    ADD CONSTRAINT fk_icg_entities_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env) NOT VALID;

ALTER TABLE icg_gates
    ADD CONSTRAINT fk_icg_gates_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env) NOT VALID;

ALTER TABLE icg_session_markers
    ADD CONSTRAINT fk_icg_session_markers_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env) NOT VALID;

ALTER TABLE icg_compliance_runs
    ADD CONSTRAINT fk_icg_compliance_runs_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env) NOT VALID;

ALTER TABLE icg_assessments
    ADD CONSTRAINT fk_icg_assessments_env FOREIGN KEY (env) REFERENCES icg_env_workspace(env) NOT VALID;
