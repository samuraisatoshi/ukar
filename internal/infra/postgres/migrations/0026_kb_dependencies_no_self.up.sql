-- 0026_kb_dependencies_no_self: defence-in-depth for the application-layer
-- self-dependency guard. A row where card_id = target_id can never be
-- satisfied (a card waiting on / blocking itself), so reject it at the schema
-- level. Guarded so the down -> up idempotency cycle does not fail.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_no_self_dep'
    ) THEN
        ALTER TABLE kb_dependencies
            ADD CONSTRAINT chk_no_self_dep CHECK (card_id <> target_id);
    END IF;
END $$;
