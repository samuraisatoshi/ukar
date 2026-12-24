ALTER TABLE card_tasks
    DROP COLUMN IF EXISTS failed_premise_id,
    DROP COLUMN IF EXISTS active_premise_id,
    DROP COLUMN IF EXISTS premise_check_required,
    DROP COLUMN IF EXISTS consecutive_failures;
