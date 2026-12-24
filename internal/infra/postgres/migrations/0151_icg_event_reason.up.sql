-- CD-ICG-MCP-CORRECTION-SURFACE: why a graph correction was made, recorded next to
-- who and when. Additive and defaulted, so rows written before this stay valid.
ALTER TABLE icg_entity_events ADD COLUMN IF NOT EXISTS reason TEXT NOT NULL DEFAULT '';
