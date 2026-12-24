-- 0008_dm_scope_state: last-known extraction state per workspace (one row each).
-- file_list is nullable: NULL when no extraction has been run or when the
-- extractor does not track individual files (e.g. full-tree syntax mode).
-- updated_at is supplied by the application layer.
CREATE TABLE IF NOT EXISTS dm_scope_state (
    workspace_id TEXT PRIMARY KEY,
    last_mode    TEXT NOT NULL,
    file_list    JSONB,
    updated_at   TIMESTAMPTZ NOT NULL
);
