-- 0133_skillforge_candidates (EP-SKILL-AUTOCREATE): tracks repeatable
-- procedures detected by CandidateDetectionService's two-stage filter
-- (embedding search via RAGIndexer + LLM judgment via inference.LocalInference)
-- when a KBEntry is published. A candidate's identity is the growing SET of
-- KB entry IDs in source_kb_ids, not any single entry's text — a candidate is
-- only created once TWO occurrences are confirmed (reuse_count starts at 2),
-- and a 3rd+ confirmed occurrence is found via a source_kb_ids containment
-- lookup (idx_skillforge_candidates_source_kb_ids) keyed on whichever member
-- the embedding search happened to match, then incremented with a single
-- atomic UPDATE (reuse_count = reuse_count + 1, source_kb_ids appended) —
-- never a read-then-write. trigger_phrase_hash (derived from the anchor/
-- oldest entry's Problem text) remains UNIQUE as a safety net against two
-- concurrent detections both creating a fresh candidate for the same anchor.
-- status mirrors skillforge.CandidateStatus (draft/promoted/rejected);
-- promoted_path is populated only once promoted.
CREATE TABLE IF NOT EXISTS skillforge_candidates (
    id                  TEXT PRIMARY KEY,
    title               TEXT NOT NULL,
    body_template       TEXT NOT NULL,
    trigger_phrase      TEXT NOT NULL,
    trigger_phrase_hash TEXT NOT NULL,
    source_kb_ids       JSONB NOT NULL DEFAULT '[]',
    source_card_ids     JSONB NOT NULL DEFAULT '[]',
    reuse_count         INTEGER NOT NULL DEFAULT 1,
    status              TEXT NOT NULL DEFAULT 'draft',
    promoted_path       TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skillforge_candidates_trigger_hash ON skillforge_candidates(trigger_phrase_hash);
CREATE INDEX IF NOT EXISTS idx_skillforge_candidates_status ON skillforge_candidates(status);
-- GIN index backing FindCandidateByKBEntryID's `source_kb_ids @> to_jsonb($1::text)`
-- containment lookup — the query CandidateDetectionService relies on to find
-- whether a matched historical KB entry already belongs to a tracked candidate.
CREATE INDEX IF NOT EXISTS idx_skillforge_candidates_source_kb_ids ON skillforge_candidates USING GIN (source_kb_ids);
