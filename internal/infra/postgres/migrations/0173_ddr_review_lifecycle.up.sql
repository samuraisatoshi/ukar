-- Upgrade ddr into a workspace-scoped, reviewable decision record and add
-- PostgreSQL-backed executable review policies (EP-DECISION-REVIEW-01, #36).
ALTER TABLE ddr DROP CONSTRAINT IF EXISTS ddr_pkey;
ALTER TABLE ddr ADD PRIMARY KEY (workspace_id, id);

ALTER TABLE ddr
    ADD COLUMN IF NOT EXISTS card_id               TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS status                TEXT NOT NULL DEFAULT 'proposed',
    ADD COLUMN IF NOT EXISTS reversibility         TEXT NOT NULL DEFAULT 'reversible',
    ADD COLUMN IF NOT EXISTS blast_radius          TEXT NOT NULL DEFAULT 'local',
    ADD COLUMN IF NOT EXISTS required_review_tier  TEXT NOT NULL DEFAULT 'auto',
    ADD COLUMN IF NOT EXISTS author_id             TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reviewer_id           TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS review_note           TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS content_hash          TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reviewed_content_hash TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS superseded_by         TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS evidence_ref          TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS forced_override       BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS reviewed_at           TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS activated_at          TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_ddr_workspace_card ON ddr (workspace_id, card_id);
CREATE INDEX IF NOT EXISTS idx_ddr_workspace_status ON ddr (workspace_id, status);

CREATE TABLE IF NOT EXISTS kanban_review_policies (
    workspace_id TEXT PRIMARY KEY,
    rules_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    policy_hash  TEXT NOT NULL DEFAULT '',
    updated_by   TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
