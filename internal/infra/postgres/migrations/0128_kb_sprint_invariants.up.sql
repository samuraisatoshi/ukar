-- 0128_kb_sprint_invariants (CD-SPRINT-INVARIANTS, EP-AGENT-PROFILE-HIERARCHY):
-- ordered list of durable business/operational constraints per sprint. Own
-- table (not JSONB on kb_sprints) so order is stable and future consumers
-- (epic-level adversarial gate) can query individual invariants.
CREATE TABLE IF NOT EXISTS kb_sprint_invariants (
    sprint_id    TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    invariant    TEXT NOT NULL,
    position     INTEGER NOT NULL,
    PRIMARY KEY (sprint_id, workspace_id, invariant),
    FOREIGN KEY (sprint_id, workspace_id) REFERENCES kb_sprints(id, workspace_id)
        ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE INDEX IF NOT EXISTS kb_sprint_invariants_order_idx
    ON kb_sprint_invariants (sprint_id, workspace_id, position);
