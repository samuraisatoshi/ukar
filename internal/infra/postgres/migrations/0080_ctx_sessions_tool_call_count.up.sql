-- CD-933: vocabulary_set re-query — track tool call count and last requery time.
ALTER TABLE ctx_sessions
    ADD COLUMN tool_call_count  INT       NOT NULL DEFAULT 0,
    ADD COLUMN last_requery_at  TIMESTAMPTZ;
