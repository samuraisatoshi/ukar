CREATE TABLE IF NOT EXISTS kanban_stack_verdicts (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    card_id TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL,
    patch_id TEXT NOT NULL,
    author_id TEXT NOT NULL,
    judge_id TEXT NOT NULL,
    author_vendor TEXT NOT NULL DEFAULT '',
    judge_vendor TEXT NOT NULL DEFAULT '',
    verdict TEXT NOT NULL,
    live_proof TEXT NOT NULL DEFAULT '',
    evidence_ref TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_kanban_stack_verdicts_ws_patch
    ON kanban_stack_verdicts (workspace_id, patch_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_kanban_stack_verdicts_ws_card
    ON kanban_stack_verdicts (workspace_id, card_id);
