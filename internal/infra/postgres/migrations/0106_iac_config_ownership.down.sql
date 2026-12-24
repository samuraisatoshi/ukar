-- EP-117 / CD-1170: revert shared-governance ownership markers on iac_config.
ALTER TABLE iac_config
    DROP COLUMN IF EXISTS owner_workspace_id,
    DROP COLUMN IF EXISTS platform_owned,
    DROP COLUMN IF EXISTS consumers;
