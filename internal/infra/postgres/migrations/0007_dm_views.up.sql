-- 0007_dm_views: named, re-runnable graph queries scoped to a workspace.
-- Primary key is (workspace_id, name) so view names are unique per workspace
-- but the same name may exist in different workspaces.
CREATE TABLE IF NOT EXISTS dm_views (
    workspace_id TEXT NOT NULL,
    name         TEXT NOT NULL,
    query        TEXT NOT NULL,
    PRIMARY KEY (workspace_id, name)
);
