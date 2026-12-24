-- 0132_icg_execution_plans (EP-ICG-EXECUTION-PLAN): the ICG "execução" area —
-- a formal, versioned, human-executed plan derived from a snapshot of
-- referenced entities/relations/policies. Status is a persisted FSM field
-- (draft/validated/approved/compiled/executed/verified/stale), never
-- recomputed — the property that makes it "rígido" like kanban Card/CardTask,
-- unlike the stateless icg.lifecycle-next recommendation. version supports
-- optimistic concurrency control (CAS on UPDATE ... WHERE version=$N).
CREATE TABLE IF NOT EXISTS icg_execution_plans (
    id            TEXT PRIMARY KEY,
    scope         TEXT NOT NULL,
    env           TEXT NOT NULL,
    status        TEXT NOT NULL,
    version       INTEGER NOT NULL DEFAULT 1,
    entity_refs   JSONB NOT NULL DEFAULT '[]',
    relation_refs JSONB NOT NULL DEFAULT '[]',
    policy_refs   JSONB NOT NULL DEFAULT '[]',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_icg_execution_plans_env ON icg_execution_plans(env);
CREATE INDEX IF NOT EXISTS idx_icg_execution_plans_status ON icg_execution_plans(status);
