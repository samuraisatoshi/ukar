-- 0147_runbookforge (EP-RUNBOOK-AUTOCAPTURE): the runbook-side twin of
-- skillforge. runbook_observations is the first-sighting memory (one row per
-- workspace_id + op_signature_hash) that lets the detector apply the "a single
-- occurrence does not create a candidate, a repeat does" rule; candidate_id is
-- NULL until a second sighting promotes the signature into a runbook_candidate,
-- after which the row doubles as the signature->candidate alias index.
-- runbook_candidates tracks a confirmed repeatable op (reuse_count starts at 2);
-- promotion to a live runbook is ALWAYS human-gated and recorded in
-- promoted_runbook_id. Both tables are workspace-scoped. No vector column yet:
-- the embedding/LLM fuzzy-merge stage is a documented follow-up; until then the
-- detector runs exact op-signature matching only.
CREATE TABLE IF NOT EXISTS runbook_candidates (
    id                    TEXT PRIMARY KEY,
    workspace_id          TEXT NOT NULL,
    title                 TEXT NOT NULL,
    op_skeleton           TEXT NOT NULL,
    op_signature_hash     TEXT NOT NULL,
    sample_masked         TEXT NOT NULL DEFAULT '',
    source_occurrence_ids JSONB NOT NULL DEFAULT '[]',
    reuse_count           INTEGER NOT NULL DEFAULT 1,
    status                TEXT NOT NULL DEFAULT 'draft',
    promoted_runbook_id   TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_runbook_candidates_ws_sig ON runbook_candidates(workspace_id, op_signature_hash);
CREATE INDEX IF NOT EXISTS idx_runbook_candidates_ws_status ON runbook_candidates(workspace_id, status);
-- GIN index backing IncrementCandidate's `source_occurrence_ids @> to_jsonb($2::text)`
-- idempotency guard (a retry of the same execution must not double-count).
CREATE INDEX IF NOT EXISTS idx_runbook_candidates_occ ON runbook_candidates USING GIN (source_occurrence_ids);

CREATE TABLE IF NOT EXISTS runbook_observations (
    id                  TEXT PRIMARY KEY,
    workspace_id        TEXT NOT NULL,
    op_signature_hash   TEXT NOT NULL,
    op_skeleton         TEXT NOT NULL,
    sample_masked       TEXT NOT NULL DEFAULT '',
    first_occurrence_id TEXT NOT NULL DEFAULT '',
    candidate_id        TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- UpsertSighting's ON CONFLICT target: one observation row per signature per
-- workspace, the atomic first-sighting race guard.
CREATE UNIQUE INDEX IF NOT EXISTS idx_runbook_observations_ws_sig ON runbook_observations(workspace_id, op_signature_hash);
