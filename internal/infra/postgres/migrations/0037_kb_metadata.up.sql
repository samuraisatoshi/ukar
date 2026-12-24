-- 0037_kb_metadata: add extensible metadata JSONB column to cards and epics.
-- Enables targeted jsonb_set() updates without full load+mutate+save cycles.
ALTER TABLE kb_cards ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}';
ALTER TABLE kb_epics ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}';
