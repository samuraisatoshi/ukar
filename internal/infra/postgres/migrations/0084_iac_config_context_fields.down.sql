ALTER TABLE iac_config
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS owner,
    DROP COLUMN IF EXISTS justification;
