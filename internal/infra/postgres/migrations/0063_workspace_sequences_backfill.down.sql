-- Irreversible data backfill: down is a no-op (we cannot tell which rows pre-existed).
-- Rolling back the schema does not require removing seeded sequence rows.
SELECT 1;
