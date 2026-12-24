-- 0131_tool_execution_errors (CD-ORACLE-ERROR-CONSULT, EP-100): captures every
-- 4xx/5xx response from POST/GET /tools/* so oracle.tool-error-report can
-- surface the most frequently failing tools — same telemetry-only pattern as
-- oracle_misses (EP-106 W1), never affecting the original response.
CREATE TABLE IF NOT EXISTS tool_execution_errors (
    id            TEXT PRIMARY KEY,
    tool_name     TEXT NOT NULL,
    workspace_id  TEXT NOT NULL DEFAULT '',
    status_code   INTEGER NOT NULL,
    error_message TEXT NOT NULL,
    occurred_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_tool_execution_errors_occurred_at ON tool_execution_errors(occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_tool_execution_errors_tool_name ON tool_execution_errors(tool_name);
