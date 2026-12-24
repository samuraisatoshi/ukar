-- 0129_kb_agent_profiles (CD-AGENT-PROFILE-HIERARCHY, EP-AGENT-PROFILE-HIERARCHY):
-- epic/card-scoped working context (skills/learnings/dos/donts), distinct
-- from agentregistry's global agent identity. JSONB blobs — consumed as a
-- merged view, not queried per-item.
CREATE TABLE IF NOT EXISTS kb_epic_agent_profiles (
    epic_id      TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    skills       JSONB NOT NULL DEFAULT '[]',
    learnings    JSONB NOT NULL DEFAULT '[]',
    dos          JSONB NOT NULL DEFAULT '[]',
    donts        JSONB NOT NULL DEFAULT '[]',
    updated_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (epic_id, workspace_id),
    FOREIGN KEY (epic_id, workspace_id) REFERENCES kb_epics(id, workspace_id)
        ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE TABLE IF NOT EXISTS kb_card_agent_profiles (
    card_id      TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    skills       JSONB NOT NULL DEFAULT '[]',
    learnings    JSONB NOT NULL DEFAULT '[]',
    dos          JSONB NOT NULL DEFAULT '[]',
    donts        JSONB NOT NULL DEFAULT '[]',
    updated_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (card_id, workspace_id),
    FOREIGN KEY (card_id, workspace_id) REFERENCES kb_cards(id, workspace_id)
        ON DELETE CASCADE ON UPDATE CASCADE
);
