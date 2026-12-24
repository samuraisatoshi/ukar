-- 0081 rollback
DROP INDEX IF EXISTS idx_side_tasks_category;

-- backfill NULLs before restoring NOT NULL constraint
-- (rows created as category=operational may have decision=NULL after 0081 up)
UPDATE side_tasks SET decision = '' WHERE decision IS NULL;

ALTER TABLE side_tasks
    ALTER COLUMN decision SET NOT NULL;

ALTER TABLE side_tasks
    DROP COLUMN IF EXISTS failure_analysis;
