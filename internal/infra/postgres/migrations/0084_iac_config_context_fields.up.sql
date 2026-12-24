-- Migration 0084: add mandatory governance context fields to iac_config
-- Existing rows get 'UNSET' as default; application layer treats 'UNSET' as
-- missing context and returns 422 until fields are back-filled.
ALTER TABLE iac_config
    ADD COLUMN IF NOT EXISTS description   TEXT NOT NULL DEFAULT 'UNSET',
    ADD COLUMN IF NOT EXISTS owner         TEXT NOT NULL DEFAULT 'UNSET',
    ADD COLUMN IF NOT EXISTS justification TEXT NOT NULL DEFAULT 'UNSET';
