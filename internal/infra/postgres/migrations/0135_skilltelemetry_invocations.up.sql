-- 0135_skilltelemetry_invocations (EP-SKILL-USAGE-FEEDBACK): records every
-- skill invocation and its eventual outcome (success/failure/unknown).
-- card_id/card_task_id are nullable-by-convention (empty string, not NULL,
-- to keep equality lookups simple) — a skill can run outside any
-- card/cardtask context, and such rows are legitimately never resolved.
CREATE TABLE IF NOT EXISTS skilltelemetry_invocations (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT NOT NULL,
    skill_name    TEXT NOT NULL,
    card_id       TEXT NOT NULL DEFAULT '',
    card_task_id  TEXT NOT NULL DEFAULT '',
    invoked_at    TIMESTAMPTZ NOT NULL,
    outcome       TEXT NOT NULL DEFAULT 'unknown',
    resolved_at   TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_skilltelemetry_invocations_card_task ON skilltelemetry_invocations(card_task_id) WHERE card_task_id <> '';
CREATE INDEX IF NOT EXISTS idx_skilltelemetry_invocations_card ON skilltelemetry_invocations(card_id) WHERE card_id <> '';
CREATE INDEX IF NOT EXISTS idx_skilltelemetry_invocations_workspace ON skilltelemetry_invocations(workspace_id);
