CREATE TABLE IF NOT EXISTS agent_profiles (
    id              TEXT PRIMARY KEY CHECK (id ~ '^[a-z][a-z0-9-]{0,63}$'),
    display_name    TEXT NOT NULL DEFAULT '',
    role            TEXT NOT NULL CHECK (role IN (
                        'orchestrator','specialist','reviewer','tester',
                        'documenter','security_auditor','architect','devops')),
    system_prompt   TEXT NOT NULL DEFAULT '' CHECK (octet_length(system_prompt) <= 10000),
    model_primary   TEXT NOT NULL DEFAULT '',
    model_fallbacks TEXT[] NOT NULL DEFAULT '{}',
    capabilities    TEXT[] NOT NULL DEFAULT '{}',
    allowed_tools   TEXT[] NOT NULL DEFAULT '{}',
    status          TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('active','inactive','draft')),
    built_in        BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_agent_profiles_capabilities
    ON agent_profiles USING GIN (capabilities);

CREATE INDEX IF NOT EXISTS idx_agent_profiles_status_active
    ON agent_profiles (id) WHERE status = 'active';

CREATE INDEX IF NOT EXISTS idx_agent_profiles_role
    ON agent_profiles (role);
