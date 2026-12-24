-- 0041_envsnap.down.sql
DROP TRIGGER IF EXISTS trg_env_snapshots_immutable ON env_snapshots;
DROP FUNCTION IF EXISTS env_snapshots_immutable();
DROP TABLE IF EXISTS env_merge_resolutions;
ALTER TABLE env_configs DROP CONSTRAINT IF EXISTS fk_env_configs_baseline_hash;
DROP TABLE IF EXISTS env_snapshots;
DROP TABLE IF EXISTS env_configs;
