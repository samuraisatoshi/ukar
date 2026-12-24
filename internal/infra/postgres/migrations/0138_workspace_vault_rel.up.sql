-- CD-WORKSPACE-VAULTREL-FIELD: vault path relative to Directory, independent
-- of GitRoot. Empty means the legacy default ("obsidian-vault") is used.
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS vault_rel TEXT;
