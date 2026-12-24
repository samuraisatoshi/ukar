-- 0090: icg_assessments — scheduled periodic compliance evaluation per env.
CREATE TABLE IF NOT EXISTS icg_assessments (
    env              TEXT PRIMARY KEY,
    interval_minutes INTEGER NOT NULL CHECK (interval_minutes > 0),
    last_run_at      TIMESTAMPTZ,
    next_run_at      TIMESTAMPTZ NOT NULL,
    active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
