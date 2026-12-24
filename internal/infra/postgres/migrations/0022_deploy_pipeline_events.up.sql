-- 0022_deploy_pipeline_events: ordered audit log of status transitions for a
-- deploy pipeline. seq is a monotonically increasing integer within a pipeline.
-- note is an optional human-readable annotation. Rows cascade-delete with the
-- parent pipeline. at is supplied by the application layer.
CREATE TABLE IF NOT EXISTS deploy_pipeline_events (
    pipeline_id TEXT        NOT NULL REFERENCES deploy_pipelines (id) ON DELETE CASCADE,
    seq         INT         NOT NULL,
    status      TEXT        NOT NULL,
    stage       TEXT        NOT NULL,
    note        TEXT        NOT NULL DEFAULT '',
    at          TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (pipeline_id, seq)
);
