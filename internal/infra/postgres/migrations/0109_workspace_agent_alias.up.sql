-- 0109 (CD-1232, EP-120 W3): per-workspace canonical agent alias.
-- The resident (kind=fixed) agent's alias is the workspace's canonical name, which
-- is NOT mechanically derivable from the workspace id. Store it explicitly; a slug of the id is the fallback.
ALTER TABLE workspaces
    ADD COLUMN IF NOT EXISTS agent_alias TEXT NOT NULL DEFAULT '';

-- Seed the known canonical broker name so its addressing survives the cutover
-- (the resident agent of UKAR is addressed as AGENTIC-BUILDER).
UPDATE workspaces SET agent_alias = 'AGENTIC-BUILDER'
    WHERE id = 'UKAR' AND agent_alias = '';
