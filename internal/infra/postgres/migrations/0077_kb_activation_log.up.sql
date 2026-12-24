CREATE TABLE IF NOT EXISTS kb_activation_log (
    id           TEXT PRIMARY KEY,
    session_id   TEXT,
    card_id      TEXT,
    kb_entry_ids TEXT[] NOT NULL,
    outcome      TEXT NOT NULL DEFAULT 'inconclusive',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
