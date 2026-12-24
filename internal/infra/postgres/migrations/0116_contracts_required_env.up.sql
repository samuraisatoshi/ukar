-- CD-CONTRACT-REQUIRED-ENV: canonical contract declares env keys per target
-- service; consumed by deploy_preflight as the blocking contract-required-env
-- check. '{}' = no declaration (pre-existing contracts unaffected).
ALTER TABLE contracts ADD COLUMN IF NOT EXISTS required_env JSONB NOT NULL DEFAULT '{}'::jsonb;
