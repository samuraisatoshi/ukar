-- ADR-017: persist scoped remote mcp_api_key A2A identity bindings across restarts.
CREATE TABLE IF NOT EXISTS a2a_apikey_bindings (
    scope         TEXT NOT NULL,
    ws_lower      TEXT NOT NULL,
    subject_lower TEXT NOT NULL,
    key_id        TEXT NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, ws_lower, subject_lower)
);

CREATE INDEX IF NOT EXISTS idx_a2a_apikey_bindings_key_id
    ON a2a_apikey_bindings (key_id);
