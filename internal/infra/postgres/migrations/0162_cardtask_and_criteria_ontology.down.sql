ALTER TABLE kb_criteria
    DROP COLUMN IF EXISTS rule_id;

ALTER TABLE card_task_contracts
    DROP COLUMN IF EXISTS addresses_problems,
    DROP COLUMN IF EXISTS targets_capability,
    DROP COLUMN IF EXISTS implements_rules;
