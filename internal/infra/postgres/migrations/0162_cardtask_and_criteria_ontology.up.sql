ALTER TABLE card_task_contracts
    ADD COLUMN IF NOT EXISTS implements_rules   JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS targets_capability TEXT  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS addresses_problems JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE kb_criteria
    ADD COLUMN IF NOT EXISTS rule_id TEXT NOT NULL DEFAULT '';
