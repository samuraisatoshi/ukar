-- 0023_deploy_gates: quality/approval gates that must pass for a pipeline to
-- advance through a stage. status: pending | passed | failed | skipped.
-- evidence holds the proof supplied on resolution. resolved_at is nullable and
-- is supplied by the application layer when the gate reaches a terminal status.
-- Rows cascade-delete with the parent pipeline.
CREATE TABLE IF NOT EXISTS deploy_gates (
    pipeline_id TEXT        NOT NULL REFERENCES deploy_pipelines (id) ON DELETE CASCADE,
    stage       TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    status      TEXT        NOT NULL DEFAULT 'pending',
    evidence    TEXT        NOT NULL DEFAULT '',
    resolved_at TIMESTAMPTZ,
    PRIMARY KEY (pipeline_id, stage, name)
);
