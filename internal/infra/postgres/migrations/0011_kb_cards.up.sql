-- 0011_kb_cards: executable work items moving through the board lifecycle.
-- epic_id/sprint_id are nullable and SET NULL on parent removal so a card
-- survives the deletion of its epic or sprint. git_phase mirrors the domain
-- GitPhase value object. Timestamps are supplied by the application layer.
CREATE TABLE IF NOT EXISTS kb_cards (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL,
    priority     TEXT NOT NULL,
    epic_id      TEXT REFERENCES kb_epics(id) ON DELETE SET NULL,
    sprint_id    TEXT REFERENCES kb_sprints(id) ON DELETE SET NULL,
    agent        TEXT NOT NULL DEFAULT '',
    scope_doc    TEXT NOT NULL DEFAULT '',
    git_phase    TEXT NOT NULL DEFAULT 'none',
    branch       TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    started_at   TIMESTAMPTZ
);

-- Board view / WIP counting query by status within a workspace.
CREATE INDEX IF NOT EXISTS kb_cards_workspace_status_idx
    ON kb_cards (workspace_id, status);
-- Sprint and epic rollups.
CREATE INDEX IF NOT EXISTS kb_cards_sprint_idx ON kb_cards (sprint_id);
CREATE INDEX IF NOT EXISTS kb_cards_epic_idx ON kb_cards (epic_id);
