-- Reverses 0117. NOTE: this only succeeds while every workspace_id still has
-- at most one scope_key row (i.e. before any workspace has been analysed with
-- more than one root/language/mode combination since this migration applied)
-- — restoring PRIMARY KEY (workspace_id) alone would otherwise violate
-- uniqueness. That is expected: once multi-scope data exists, rolling back
-- this migration requires a deliberate data decision (which scope_key wins
-- per workspace), not an automatic down migration.
--
-- OPERATIONAL CONSEQUENCE of a failed down (verified against real PG 17):
-- golang-migrate sends this whole file as one simple-query message inside an
-- implicit transaction, so a uniqueness violation rolls back cleanly — the
-- table is left exactly as it was. BUT golang-migrate marks the target
-- version "dirty" BEFORE running the down statements and only clears the flag
-- on success (migrate.go: SetVersion(target, true) before Run, cleared after).
-- A failed down therefore leaves schema_migrations dirty=true even though the
-- table itself is fine — the NEXT `RunMigrations` on boot returns ErrDirty and
-- ukar-core refuses to start until an operator runs `migrate force <version>`
-- to manually clear the dirty flag. Budget for that manual step; it is not
-- automatic.
ALTER TABLE dm_scope_state DROP CONSTRAINT IF EXISTS dm_scope_state_pkey;
ALTER TABLE dm_scope_state ADD PRIMARY KEY (workspace_id);
ALTER TABLE dm_scope_state DROP COLUMN IF EXISTS scope_key;
