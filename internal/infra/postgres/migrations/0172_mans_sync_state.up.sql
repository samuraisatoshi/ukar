CREATE TABLE IF NOT EXISTS mans_sync_episodes (
    workspace_id TEXT        NOT NULL,
    scope_key    TEXT        NOT NULL,
    topic        TEXT        NOT NULL DEFAULT 'general',
    episode_id   BIGINT      NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, scope_key)
);

CREATE TABLE IF NOT EXISTS mans_sync_antigens (
    workspace_id TEXT        NOT NULL,
    card_id      TEXT        NOT NULL,
    topic        TEXT        NOT NULL DEFAULT 'general',
    antigen_id   TEXT        NOT NULL,
    resolved     BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at  TIMESTAMPTZ,
    PRIMARY KEY (workspace_id, card_id, antigen_id)
);

CREATE INDEX IF NOT EXISTS idx_mans_sync_antigens_open
    ON mans_sync_antigens (workspace_id, card_id)
    WHERE NOT resolved;
