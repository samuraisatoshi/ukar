-- 0125_kb_sprint_dependencies (CD-SPRINT-VALUE-BINDING): directed depends_on
-- edges between sprints, mirroring kb_dependencies (0013/0069) for cards.
-- target_id has no hard FK so forward references to not-yet-created sprints
-- are allowed. Rows cascade-delete/update with the owning sprint (workspace_id
-- re-stamp via kanban.workspace-reassign, same reasoning as CD-745).
CREATE TABLE IF NOT EXISTS kb_sprint_dependencies (
    sprint_id    TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    target_id    TEXT NOT NULL,
    relation     TEXT NOT NULL CHECK (relation = 'depends_on'),
    PRIMARY KEY (sprint_id, workspace_id, target_id, relation),
    FOREIGN KEY (sprint_id, workspace_id) REFERENCES kb_sprints(id, workspace_id)
        ON DELETE CASCADE ON UPDATE CASCADE
);

-- Reverse lookups (e.g. "which sprints depend on this one").
CREATE INDEX IF NOT EXISTS kb_sprint_dependencies_target_idx
    ON kb_sprint_dependencies (target_id, workspace_id, relation);
