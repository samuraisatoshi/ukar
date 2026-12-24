-- 0082: sidetask — add workspace_id scoping
-- Binds side_tasks to a workspace to prevent cross-workspace data leakage.
-- Required before RAG indexing of sidetasks can work with correct isolation.

ALTER TABLE side_tasks
    ADD COLUMN IF NOT EXISTS workspace_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_side_tasks_workspace_id ON side_tasks(workspace_id);
