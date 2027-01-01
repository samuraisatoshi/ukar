DROP TABLE IF EXISTS kanban_review_policies;

DROP INDEX IF EXISTS idx_ddr_workspace_status;
DROP INDEX IF EXISTS idx_ddr_workspace_card;

ALTER TABLE ddr
    DROP COLUMN IF EXISTS activated_at,
    DROP COLUMN IF EXISTS reviewed_at,
    DROP COLUMN IF EXISTS forced_override,
    DROP COLUMN IF EXISTS evidence_ref,
    DROP COLUMN IF EXISTS superseded_by,
    DROP COLUMN IF EXISTS reviewed_content_hash,
    DROP COLUMN IF EXISTS content_hash,
    DROP COLUMN IF EXISTS review_note,
    DROP COLUMN IF EXISTS reviewer_id,
    DROP COLUMN IF EXISTS author_id,
    DROP COLUMN IF EXISTS required_review_tier,
    DROP COLUMN IF EXISTS blast_radius,
    DROP COLUMN IF EXISTS reversibility,
    DROP COLUMN IF EXISTS status,
    DROP COLUMN IF EXISTS card_id;

ALTER TABLE ddr DROP CONSTRAINT IF EXISTS ddr_pkey;
ALTER TABLE ddr ADD PRIMARY KEY (id);
