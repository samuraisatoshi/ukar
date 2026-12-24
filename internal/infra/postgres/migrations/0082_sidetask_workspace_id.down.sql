-- 0082 rollback
DROP INDEX IF EXISTS idx_side_tasks_workspace_id;

ALTER TABLE side_tasks
    DROP COLUMN IF EXISTS workspace_id;
