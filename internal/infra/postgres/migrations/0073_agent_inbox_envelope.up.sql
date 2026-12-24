-- 0073_agent_inbox_envelope (CD-907): add envelope_json column so structured
-- MessageEnvelope is persisted alongside the payload. NULL = legacy plain-text send.
ALTER TABLE agent_inbox ADD COLUMN IF NOT EXISTS envelope_json TEXT;
