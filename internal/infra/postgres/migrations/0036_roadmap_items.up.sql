CREATE TABLE IF NOT EXISTS roadmap_items (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    release_id TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT,
    epic_ids JSONB NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'planned',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_roadmap_items_release ON roadmap_items(release_id);
