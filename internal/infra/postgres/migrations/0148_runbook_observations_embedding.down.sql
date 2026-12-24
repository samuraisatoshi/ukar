DROP INDEX IF EXISTS runbook_observations_embedding_idx;
ALTER TABLE runbook_observations DROP COLUMN IF EXISTS embedding;
