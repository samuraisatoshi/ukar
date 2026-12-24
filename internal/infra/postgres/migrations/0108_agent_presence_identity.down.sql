-- 0108 down (CD-1232, EP-120 W1).
DROP INDEX IF EXISTS agent_presence_kind_idx;
DROP INDEX IF EXISTS agent_presence_identity_idx;
ALTER TABLE agent_presence DROP COLUMN IF EXISTS kind;
