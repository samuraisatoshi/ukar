CREATE TABLE IF NOT EXISTS workspaces (
    id                   TEXT         PRIMARY KEY,
    name                 TEXT         NOT NULL,
    directory            TEXT         NOT NULL UNIQUE,
    description          TEXT,
    status               TEXT         NOT NULL DEFAULT 'active',
    primary_language     TEXT,
    tech_stack           JSONB        NOT NULL DEFAULT '[]',
    deploy_target        TEXT,
    repo_type            TEXT,
    metadata             JSONB        NOT NULL DEFAULT '{}',
    contracts_authority  JSONB        NOT NULL DEFAULT '[]',
    active_env           TEXT,
    token_balance_usd    NUMERIC(12,6) NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
