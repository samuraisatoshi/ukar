-- 0155: each relation lists the scopes that produced it (CD-DOMAINMAP-RELATION-OWNERSHIP).
-- NULL marks a legacy row from before this column.
ALTER TABLE dm_relations ADD COLUMN IF NOT EXISTS scope_keys text[];
