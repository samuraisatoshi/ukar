-- 0041_envsnap.up.sql
-- EP-040: Environment variable snapshot domain (envsnap)
-- Two-table design: env_configs (mutable) + env_snapshots (append-only, immutable).
-- Trigger-enforced immutability is the primary guard; REVOKE is defense-in-depth.

CREATE TABLE IF NOT EXISTS env_configs (
    id              TEXT        NOT NULL PRIMARY KEY,
    workspace_id    TEXT        NOT NULL,
    name            TEXT        NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
    status          TEXT        NOT NULL DEFAULT 'active'
                                CHECK (status IN ('active', 'deleted')),
    baseline_hash   TEXT,       -- FK to env_snapshots.hash added below (forward ref)
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    UNIQUE (workspace_id, name)
);

CREATE TABLE IF NOT EXISTS env_snapshots (
    hash            TEXT        NOT NULL PRIMARY KEY,   -- SHA-256 hex; content-addressed
    env_config_id   TEXT        NOT NULL REFERENCES env_configs(id) ON DELETE RESTRICT,
    seq             BIGINT      GENERATED ALWAYS AS IDENTITY,
    hash_algorithm  TEXT        NOT NULL DEFAULT 'sha256-sorted-kv-v1',
    entries         JSONB       NOT NULL DEFAULT '[]',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (env_config_id, seq)
);

-- Forward FK: env_configs.baseline_hash → env_snapshots.hash
-- DEFERRABLE allows inserting config before snapshot in same tx.
ALTER TABLE env_configs
    ADD CONSTRAINT fk_env_configs_baseline_hash
    FOREIGN KEY (baseline_hash) REFERENCES env_snapshots(hash)
    ON DELETE RESTRICT
    DEFERRABLE INITIALLY DEFERRED;

-- Immutability trigger (primary enforcement — REVOKE FROM PUBLIC does not protect owner role)
CREATE OR REPLACE FUNCTION env_snapshots_immutable()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'env_snapshots rows are immutable (EP-040 envsnap): hash=% seq=%',
        OLD.hash, OLD.seq;
END;
$$;

CREATE TRIGGER trg_env_snapshots_immutable
    BEFORE UPDATE OR DELETE ON env_snapshots
    FOR EACH ROW EXECUTE FUNCTION env_snapshots_immutable();

-- Defense-in-depth: also revoke from PUBLIC
REVOKE UPDATE, DELETE, TRUNCATE ON env_snapshots FROM PUBLIC;

-- Merge resolutions child table (lazy-loaded; not returned in list queries)
CREATE TABLE IF NOT EXISTS env_merge_resolutions (
    snapshot_hash   TEXT        NOT NULL REFERENCES env_snapshots(hash) ON DELETE CASCADE,
    key             TEXT        NOT NULL CHECK (length(key) BETWEEN 1 AND 256),
    resolution      TEXT        NOT NULL,
    PRIMARY KEY (snapshot_hash, key)
);

-- Indexes
CREATE INDEX IF NOT EXISTS idx_env_snapshots_config_seq
    ON env_snapshots (env_config_id, seq DESC);

CREATE INDEX IF NOT EXISTS idx_env_snapshots_config_created
    ON env_snapshots (env_config_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_env_configs_workspace
    ON env_configs (workspace_id, status);
