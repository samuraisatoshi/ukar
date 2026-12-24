-- 0117_dm_scope_state_scope_key: EP-DOMAINMAP-MULTI-ROOT. dm_scope_state moves
-- from one row per WORKSPACE to one row per (workspace_id, scope_key) — a
-- scope_key identifies a (root, language, mode) scan combination (see
-- domainmap.ComputeScopeKey). Without this, analysing a second root/language/
-- mode combination for the same workspace silently pruned every entity from
-- the first, because the stale-entity diff compared against a single
-- workspace-wide file_list. scope_key='' is the legacy single-scope-per-
-- workspace shape, preserved via DEFAULT for any pre-existing row.
ALTER TABLE dm_scope_state ADD COLUMN IF NOT EXISTS scope_key TEXT NOT NULL DEFAULT '';
ALTER TABLE dm_scope_state DROP CONSTRAINT IF EXISTS dm_scope_state_pkey;
ALTER TABLE dm_scope_state ADD PRIMARY KEY (workspace_id, scope_key);
