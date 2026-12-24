-- CD-925: workspace_kb enrichment — novos campos semânticos + failed_attempts JSONB
ALTER TABLE workspace_kb
    ADD COLUMN context            TEXT,
    ADD COLUMN counter_conditions TEXT,
    ADD COLUMN confidence         REAL DEFAULT 0.7,
    ADD COLUMN retrieval_count    INT DEFAULT 0,
    ADD COLUMN success_count      INT DEFAULT 0,
    ADD COLUMN needs_review       BOOLEAN DEFAULT false,
    ADD COLUMN card_id            TEXT,
    ADD COLUMN sprint_id          TEXT,
    ADD COLUMN session_id         TEXT REFERENCES ctx_sessions(id) ON DELETE SET NULL;

ALTER TABLE workspace_kb ADD COLUMN failed_attempts JSONB DEFAULT '[]';

UPDATE workspace_kb
SET failed_attempts = (
    SELECT jsonb_agg(
        jsonb_build_object(
            'attempt',      fa,
            'reason_tried', '',
            'why_failed',   '',
            'taught_us',    ''
        )
    )
    -- failed_approaches é JSONB (migration 0056), não array nativo: iterar os
    -- elementos como texto. unnest()/array_length() só valem p/ arrays nativos e
    -- quebram um `migrate up` do zero no plan-time (CD-MIGRATE-JSONB-0078).
    FROM jsonb_array_elements_text(failed_approaches) AS fa
)
WHERE failed_approaches IS NOT NULL
  AND jsonb_typeof(failed_approaches) = 'array'
  AND jsonb_array_length(failed_approaches) > 0;
