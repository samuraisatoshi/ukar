-- 0144 (CD-CARDTASK-DISCARDED-STATE): CardTask FSM gains a terminal
-- "discarded" state (draft/ready/doing -> discarded), always carrying a
-- reason — the row is never deleted, so this is the audit trail for why a
-- task was abandoned/superseded.

ALTER TABLE card_tasks
    ADD COLUMN discarded_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN discarded_at TIMESTAMPTZ;
