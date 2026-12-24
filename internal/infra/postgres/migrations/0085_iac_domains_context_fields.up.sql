-- Migration 0085: add mandatory governance context fields to iac_domains.
-- Existing rows get 'UNSET' as default; R5 conformance rule detects UNSET
-- entries and flags them as missing governance context.
ALTER TABLE iac_domains
    ADD COLUMN IF NOT EXISTS description   TEXT NOT NULL DEFAULT 'UNSET',
    ADD COLUMN IF NOT EXISTS owner         TEXT NOT NULL DEFAULT 'UNSET',
    ADD COLUMN IF NOT EXISTS justification TEXT NOT NULL DEFAULT 'UNSET';
