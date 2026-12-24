-- 0127 (CD-SPRINT-VALUE-BINDING): indices into the parent Card's acceptance
-- criteria that this CardTask advances. JSONB int array, same pattern as the
-- other TaskContract slice columns (acceptance_criteria, dependencies, ...).
ALTER TABLE card_task_contracts
    ADD COLUMN IF NOT EXISTS satisfies_criteria JSONB NOT NULL DEFAULT '[]';
