-- EP-ORG-CHART-LANDER-01: Claim-first card ownership and single-writer serialized Lander queue.
CREATE TABLE IF NOT EXISTS kb_card_claims (
    workspace_id TEXT        NOT NULL,
    card_id      TEXT        NOT NULL,
    claimed_by   TEXT        NOT NULL,
    org_role     TEXT        NOT NULL DEFAULT 'executor',
    claimed_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace_id, card_id)
);

CREATE INDEX IF NOT EXISTS idx_kb_card_claims_expires
    ON kb_card_claims (workspace_id, expires_at);

CREATE TABLE IF NOT EXISTS swarm_landing_queue (
    workspace_id  TEXT        NOT NULL,
    id            TEXT        NOT NULL,
    card_id       TEXT        NOT NULL,
    source_branch TEXT        NOT NULL,
    target_branch TEXT        NOT NULL DEFAULT 'main',
    requested_by  TEXT        NOT NULL,
    claimed_role  TEXT        NOT NULL DEFAULT 'executor',
    lander_id     TEXT        NOT NULL DEFAULT '',
    status        TEXT        NOT NULL DEFAULT 'queued',
    gate_summary  JSONB       NOT NULL DEFAULT '{}'::jsonb,
    error_reason  TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at    TIMESTAMPTZ,
    finished_at   TIMESTAMPTZ,
    PRIMARY KEY (workspace_id, id),
    CHECK (status IN ('queued', 'verifying', 'landed', 'rejected'))
);

-- Hard DB-level single-writer lock: at most one verifying landing per (workspace, target_branch).
CREATE UNIQUE INDEX IF NOT EXISTS uq_swarm_landing_verifying
    ON swarm_landing_queue (workspace_id, target_branch)
    WHERE status = 'verifying';

CREATE INDEX IF NOT EXISTS idx_swarm_landing_queue_order
    ON swarm_landing_queue (workspace_id, target_branch, status, created_at);
