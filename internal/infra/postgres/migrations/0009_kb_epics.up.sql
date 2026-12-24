-- 0009_kb_epics: feature-level epics for the kanban bounded context.
-- Lifecycle status: backlog | in_progress | pending_approval | done. The G-1
-- invariant (at most one in_progress epic per workspace) is enforced in the
-- application layer. Timestamps are supplied by the application layer.
CREATE TABLE IF NOT EXISTS kb_epics (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL,
    priority     TEXT NOT NULL,
    release_tag  TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    started_at   TIMESTAMPTZ,
    approved_at  TIMESTAMPTZ
);

-- Supports listing epics by workspace and enforcing the single-in_progress rule.
CREATE INDEX IF NOT EXISTS kb_epics_workspace_status_idx
    ON kb_epics (workspace_id, status);
