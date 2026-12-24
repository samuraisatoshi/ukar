-- 0161 (CD-ONTO-02): Unified domain ontology schema (TBox, workspace-scoped ABox nodes/edges, drift log, recursive lineage view).

CREATE TABLE IF NOT EXISTS onto_classes (
    id           TEXT PRIMARY KEY,
    parent_id    TEXT REFERENCES onto_classes(id),
    abstract     BOOLEAN NOT NULL DEFAULT false,
    tbox_version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS onto_relation_types (
    id              TEXT PRIMARY KEY,
    domain_classes  TEXT[] NOT NULL,
    range_classes   TEXT[] NOT NULL,
    tbox_version    INTEGER NOT NULL DEFAULT 1
);

INSERT INTO onto_classes (id, parent_id, abstract, tbox_version) VALUES
    ('entity', NULL, true, 1),
    ('intent', 'entity', true, 1),
    ('objective', 'intent', false, 1),
    ('problem', 'intent', false, 1),
    ('semantic', 'entity', true, 1),
    ('capability', 'semantic', false, 1),
    ('business_rule', 'semantic', false, 1),
    ('invariant', 'semantic', false, 1),
    ('governance', 'entity', true, 1),
    ('decision', 'governance', false, 1),
    ('constraint', 'governance', false, 1),
    ('artifact', 'entity', true, 1),
    ('code_entity', 'artifact', false, 1),
    ('icg_entity', 'artifact', false, 1),
    ('kanban_epic', 'artifact', false, 1),
    ('kanban_card', 'artifact', false, 1),
    ('cardtask', 'artifact', false, 1),
    ('vault_doc', 'artifact', false, 1),
    ('tla_spec', 'artifact', false, 1)
ON CONFLICT (id) DO NOTHING;

INSERT INTO onto_relation_types (id, domain_classes, range_classes, tbox_version) VALUES
    ('motivated_by',     ARRAY['objective','capability','decision'], ARRAY['problem','objective'], 1),
    ('decomposes_into',  ARRAY['objective','capability','problem','business_rule'], ARRAY['objective','capability','problem','business_rule','invariant'], 1),
    ('protects',         ARRAY['business_rule','invariant','constraint','decision'], ARRAY['objective','capability'], 1),
    ('mitigates',        ARRAY['business_rule','invariant','constraint','decision','capability'], ARRAY['problem'], 1),
    ('conflicts_with',   ARRAY['business_rule','invariant','constraint','decision','objective'], ARRAY['business_rule','invariant','constraint','decision','objective'], 1),
    ('constrains',       ARRAY['constraint','invariant','decision'], ARRAY['capability','business_rule','objective','code_entity','icg_entity'], 1),
    ('supersedes',       ARRAY['decision','business_rule','constraint'], ARRAY['decision','business_rule','constraint'], 1),
    ('resolves',         ARRAY['decision','business_rule','kanban_epic','kanban_card','cardtask'], ARRAY['problem','constraint'], 1),
    ('realized_by',      ARRAY['capability','objective'], ARRAY['code_entity','cardtask','icg_entity','capability'], 1),
    ('enforced_by',      ARRAY['business_rule','invariant','constraint'], ARRAY['code_entity','cardtask','icg_entity'], 1),
    ('verified_by',      ARRAY['business_rule','invariant','objective','constraint','decision'], ARRAY['code_entity','tla_spec','cardtask','vault_doc'], 1),
    ('governed_by',      ARRAY['code_entity','icg_entity','capability','kanban_card','cardtask'], ARRAY['business_rule','invariant','constraint','decision'], 1),
    ('addresses',        ARRAY['kanban_epic','kanban_card','cardtask','decision'], ARRAY['problem','objective','capability','business_rule'], 1),
    ('deployed_on',      ARRAY['code_entity','capability'], ARRAY['icg_entity'], 1),
    ('reads_datastore',  ARRAY['code_entity','capability'], ARRAY['icg_entity'], 1),
    ('reads_secret',     ARRAY['code_entity','capability'], ARRAY['icg_entity'], 1),
    ('exposes_endpoint', ARRAY['code_entity','capability'], ARRAY['icg_entity'], 1)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS onto_nodes (
    workspace_id TEXT NOT NULL,
    id           TEXT NOT NULL,
    kind         TEXT NOT NULL REFERENCES onto_classes(id),
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'planned',
    criticality  TEXT NOT NULL DEFAULT 'medium',
    owner        TEXT NOT NULL DEFAULT '',
    content_hash TEXT NOT NULL DEFAULT '',
    metadata     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);

CREATE INDEX IF NOT EXISTS idx_onto_nodes_ws_kind_status
    ON onto_nodes (workspace_id, kind, status);

CREATE TABLE IF NOT EXISTS onto_edges (
    workspace_id TEXT NOT NULL,
    id           TEXT NOT NULL,
    from_kind    TEXT NOT NULL,
    from_id      TEXT NOT NULL,
    to_kind      TEXT NOT NULL,
    to_id        TEXT NOT NULL,
    kind         TEXT NOT NULL REFERENCES onto_relation_types(id),
    status       TEXT NOT NULL DEFAULT 'planned',
    provenance   TEXT NOT NULL DEFAULT 'authored',
    confidence   REAL NOT NULL DEFAULT 1.0,
    evidence_ref TEXT NOT NULL DEFAULT '',
    target_hash  TEXT NOT NULL DEFAULT '',
    metadata     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    UNIQUE (workspace_id, from_kind, from_id, to_kind, to_id, kind)
);

CREATE INDEX IF NOT EXISTS idx_onto_edges_from
    ON onto_edges (workspace_id, from_kind, from_id);

CREATE INDEX IF NOT EXISTS idx_onto_edges_to
    ON onto_edges (workspace_id, to_kind, to_id);

CREATE INDEX IF NOT EXISTS idx_onto_edges_ws_status
    ON onto_edges (workspace_id, status);

CREATE TABLE IF NOT EXISTS onto_drift_events (
    id           BIGSERIAL PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    edge_id      TEXT NOT NULL,
    reason       TEXT NOT NULL,
    old_hash     TEXT NOT NULL DEFAULT '',
    new_hash     TEXT NOT NULL DEFAULT '',
    resolved_at  TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_onto_drift_events_ws
    ON onto_drift_events (workspace_id, edge_id);

CREATE OR REPLACE VIEW onto_lineage_view AS
WITH RECURSIVE walk (
    workspace_id,
    root_kind,
    root_id,
    depth,
    edge_id,
    from_kind,
    from_id,
    to_kind,
    to_id,
    relation_kind,
    status,
    provenance,
    confidence,
    visited
) AS (
    SELECT e.workspace_id,
           e.from_kind,
           e.from_id,
           1,
           e.id,
           e.from_kind,
           e.from_id,
           e.to_kind,
           e.to_id,
           e.kind,
           e.status,
           e.provenance,
           e.confidence,
           ARRAY[e.from_kind || ':' || e.from_id, e.to_kind || ':' || e.to_id]
    FROM onto_edges e
    UNION ALL
    SELECT w.workspace_id,
           w.root_kind,
           w.root_id,
           w.depth + 1,
           e.id,
           e.from_kind,
           e.from_id,
           e.to_kind,
           e.to_id,
           e.kind,
           e.status,
           e.provenance,
           e.confidence,
           w.visited || (e.to_kind || ':' || e.to_id)
    FROM walk w
    JOIN onto_edges e
      ON e.workspace_id = w.workspace_id
     AND e.from_kind = w.to_kind
     AND e.from_id = w.to_id
    WHERE w.depth < 8
      AND NOT ((e.to_kind || ':' || e.to_id) = ANY(w.visited))
)
SELECT workspace_id,
       root_kind,
       root_id,
       depth,
       edge_id,
       from_kind,
       from_id,
       to_kind,
       to_id,
       relation_kind,
       status,
       provenance,
       confidence
FROM walk;
