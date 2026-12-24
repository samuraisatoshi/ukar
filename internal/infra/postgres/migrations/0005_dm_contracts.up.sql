-- 0005_dm_contracts: formal interface-compliance contracts per workspace.
CREATE TABLE IF NOT EXISTS dm_contracts (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT NOT NULL,
    name          TEXT NOT NULL,
    interface_fqn TEXT NOT NULL,
    metadata      JSONB NOT NULL DEFAULT '{}'
);

-- Supports listing all contracts for a workspace.
CREATE INDEX IF NOT EXISTS dm_contracts_workspace_idx
    ON dm_contracts (workspace_id);
