ALTER TABLE iac_domains
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS owner,
    DROP COLUMN IF EXISTS justification;
