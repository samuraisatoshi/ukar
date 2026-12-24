-- CD-SWARM-06: durable Attack-the-Premise failure counters on card_tasks.
ALTER TABLE card_tasks
    ADD COLUMN IF NOT EXISTS consecutive_failures   INT     NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS premise_check_required BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS active_premise_id      TEXT    NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS failed_premise_id      TEXT    NOT NULL DEFAULT '';
