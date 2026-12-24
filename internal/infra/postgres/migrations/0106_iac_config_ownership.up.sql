-- EP-117 / CD-1170: shared-governance ownership markers on iac_config.
-- owner_workspace_id = authoring component workspace; platform_owned = common
-- config owned by the orchestrator; consumers = dependent component workspaces.
ALTER TABLE iac_config
    ADD COLUMN IF NOT EXISTS owner_workspace_id TEXT    NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS platform_owned     BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS consumers          JSONB   NOT NULL DEFAULT '[]'::jsonb;
