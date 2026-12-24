-- 0113_kb_gates_required: kb_gates never persisted kanban.Gate.Required — the
-- domain Gate.Blocks() rule ("a failed or still-pending REQUIRED gate blocks
-- phase advancement") silently defaulted to false for every gate loaded from
-- Postgres (the column didn't exist, so PgGateRepo.queryGates never scanned
-- it), meaning no gate ever blocked phase advancement once read back from the
-- database. Every existing call site (RunGate/BuildInitialGateTasks) always
-- constructs gates with required=true, so backfilling existing rows to true
-- matches the only value ever actually written by the application.
ALTER TABLE kb_gates ADD COLUMN IF NOT EXISTS required BOOLEAN NOT NULL DEFAULT true;
