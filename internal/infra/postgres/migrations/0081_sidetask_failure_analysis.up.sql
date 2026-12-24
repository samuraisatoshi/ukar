-- 0081: sidetask — add failure_analysis + make decision nullable
-- failure_analysis captures root cause / learning when a system task fails.
-- decision becomes nullable to support standalone operational tasks that
-- don't originate from a governance decision (category=operational).

ALTER TABLE side_tasks
    ADD COLUMN IF NOT EXISTS failure_analysis TEXT;

ALTER TABLE side_tasks
    ALTER COLUMN decision DROP NOT NULL;

CREATE INDEX IF NOT EXISTS idx_side_tasks_category ON side_tasks(category);
