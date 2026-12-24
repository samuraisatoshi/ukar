-- 0042: Workspace dependency graph for EP-041 (Workspace Health).
-- Models directed workspace→workspace dependency edges.

CREATE TABLE IF NOT EXISTS workspace_nodes (
    id         TEXT        NOT NULL PRIMARY KEY,
    name       TEXT        NOT NULL DEFAULT '',
    status     TEXT        NOT NULL DEFAULT 'UNKNOWN',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS workspace_dep_graph (
    from_workspace_id TEXT        NOT NULL REFERENCES workspace_nodes(id) ON DELETE CASCADE,
    to_workspace_id   TEXT        NOT NULL REFERENCES workspace_nodes(id) ON DELETE CASCADE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (from_workspace_id, to_workspace_id),
    CHECK (from_workspace_id <> to_workspace_id)
);

CREATE INDEX IF NOT EXISTS idx_dep_graph_from ON workspace_dep_graph(from_workspace_id);
CREATE INDEX IF NOT EXISTS idx_dep_graph_to   ON workspace_dep_graph(to_workspace_id);
