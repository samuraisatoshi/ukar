CREATE TABLE IF NOT EXISTS rag_search_episodes (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    session_id   TEXT REFERENCES ctx_sessions(id) ON DELETE SET NULL,
    card_id      TEXT,
    agent_name   TEXT,
    namespace    TEXT NOT NULL DEFAULT '',
    query        TEXT NOT NULL,
    hit_count    INT NOT NULL DEFAULT 0,
    top_score    REAL,
    results_json JSONB NOT NULL DEFAULT '[]',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_rse_ws_ns ON rag_search_episodes(workspace_id, namespace);
CREATE INDEX IF NOT EXISTS idx_rse_card ON rag_search_episodes(card_id) WHERE card_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_rse_session ON rag_search_episodes(session_id) WHERE session_id IS NOT NULL;
