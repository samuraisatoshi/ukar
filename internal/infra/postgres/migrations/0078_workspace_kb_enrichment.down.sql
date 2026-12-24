-- CD-925: reverte workspace_kb enrichment (ordem inversa, sem perda de dados legado)
ALTER TABLE workspace_kb
    DROP COLUMN IF EXISTS failed_attempts,
    DROP COLUMN IF EXISTS session_id,
    DROP COLUMN IF EXISTS sprint_id,
    DROP COLUMN IF EXISTS card_id,
    DROP COLUMN IF EXISTS needs_review,
    DROP COLUMN IF EXISTS success_count,
    DROP COLUMN IF EXISTS retrieval_count,
    DROP COLUMN IF EXISTS confidence,
    DROP COLUMN IF EXISTS counter_conditions,
    DROP COLUMN IF EXISTS context;
