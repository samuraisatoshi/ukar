-- EP-116 CD-1153: run-level LLM summary column (step summaries live in steps JSONB).
ALTER TABLE runbook_runs ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '';
