-- CD-GATE-DESCRIPTION-NOT-PERSISTED: kb_gates nunca teve coluna description,
-- então Gate.Description (setado por kanban.NewGate) era perdido na gravação.
ALTER TABLE kb_gates ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
