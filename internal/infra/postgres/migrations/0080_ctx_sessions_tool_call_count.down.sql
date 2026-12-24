ALTER TABLE ctx_sessions
    DROP COLUMN IF EXISTS tool_call_count,
    DROP COLUMN IF EXISTS last_requery_at;
