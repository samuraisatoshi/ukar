-- CD-DEPLOY-MANIFEST-RETIRE: one row for each retire of a manifest, with the full manifest as it was stored.
-- No read tool returns a row, no call changes one, and the graph derivation never reads this table.
CREATE TABLE IF NOT EXISTS deploy_manifest_archive (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id TEXT        NOT NULL,
    service      TEXT        NOT NULL,
    env          TEXT        NOT NULL,
    payload      JSONB       NOT NULL,
    reason       TEXT        NOT NULL CHECK (length(reason) BETWEEN 1 AND 500),
    actor        TEXT        NOT NULL DEFAULT '',
    archived_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_deploy_manifest_archive_service
    ON deploy_manifest_archive (workspace_id, service, env, archived_at DESC);

-- Immutability trigger, the same pattern as env_snapshots (migration 0041).
CREATE OR REPLACE FUNCTION deploy_manifest_archive_immutable()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'deploy_manifest_archive rows are immutable (CD-DEPLOY-MANIFEST-RETIRE): id=%', OLD.id;
END;
$$;

DROP TRIGGER IF EXISTS trg_deploy_manifest_archive_immutable ON deploy_manifest_archive;
CREATE TRIGGER trg_deploy_manifest_archive_immutable
    BEFORE UPDATE OR DELETE ON deploy_manifest_archive
    FOR EACH ROW EXECUTE FUNCTION deploy_manifest_archive_immutable();
