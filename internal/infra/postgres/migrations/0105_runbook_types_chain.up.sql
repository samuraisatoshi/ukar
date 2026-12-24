-- EP-116 / CD-1158: runbook types + conditional chaining.
ALTER TABLE runbooks
    ADD COLUMN IF NOT EXISTS type  TEXT  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS chain JSONB NOT NULL DEFAULT '[]'::jsonb;
