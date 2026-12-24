-- Migration 0087: ICG (Infrastructure Config Graph) foundation schema.
-- Creates 7 tables: type registry (entity/relation), instance graph (entities/edges),
-- gate lifecycle (gates, session_markers) and audit trail (compliance_runs).
-- All tables are FK-safe ordered: types → entities → edges → gates/markers/runs.

-- ---------------------------------------------------------------------------
-- Type registry
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS icg_entity_types (
    id              TEXT        NOT NULL PRIMARY KEY,
    label           TEXT        NOT NULL,
    parent_types    TEXT[]      NOT NULL DEFAULT '{}',
    metadata_schema JSONB       NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS icg_relation_types (
    id          TEXT        NOT NULL PRIMARY KEY,
    label       TEXT        NOT NULL,
    from_types  TEXT[]      NOT NULL DEFAULT '{}',
    to_types    TEXT[]      NOT NULL DEFAULT '{}',
    cardinality TEXT        NOT NULL DEFAULT 'many-to-many',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- Entity instances
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS icg_entities (
    id                TEXT        NOT NULL PRIMARY KEY,
    type_id           TEXT        NOT NULL REFERENCES icg_entity_types(id) ON DELETE RESTRICT,
    env               TEXT        NOT NULL,
    name              TEXT        NOT NULL,
    parent_id         TEXT        REFERENCES icg_entities(id) ON DELETE SET NULL,
    metadata          JSONB       NOT NULL DEFAULT '{}',
    compliance_status TEXT        NOT NULL DEFAULT 'unknown',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(type_id, env, name)
);

CREATE INDEX IF NOT EXISTS icg_entities_env_idx ON icg_entities(env);
CREATE INDEX IF NOT EXISTS icg_entities_type_env_idx ON icg_entities(type_id, env);

-- ---------------------------------------------------------------------------
-- Edges (typed directed relations between entities)
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS icg_edges (
    id            TEXT        NOT NULL PRIMARY KEY,
    from_id       TEXT        NOT NULL REFERENCES icg_entities(id) ON DELETE CASCADE,
    to_id         TEXT        NOT NULL REFERENCES icg_entities(id) ON DELETE CASCADE,
    relation_type TEXT        NOT NULL REFERENCES icg_relation_types(id) ON DELETE RESTRICT,
    metadata      JSONB       NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(from_id, to_id, relation_type)
);

CREATE INDEX IF NOT EXISTS icg_edges_from_idx ON icg_edges(from_id);
CREATE INDEX IF NOT EXISTS icg_edges_to_idx ON icg_edges(to_id);

-- ---------------------------------------------------------------------------
-- Gate lifecycle
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS icg_gates (
    env            TEXT        NOT NULL PRIMARY KEY,
    status         TEXT        NOT NULL DEFAULT 'open',
    blocked_reason TEXT        NOT NULL DEFAULT '',
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    next_run_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- Session markers (checklist per session+env, TTL 4h)
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS icg_session_markers (
    session_id      TEXT        NOT NULL,
    env             TEXT        NOT NULL,
    checks          TEXT[]      NOT NULL DEFAULT '{}',
    override        BOOLEAN     NOT NULL DEFAULT false,
    override_reason TEXT        NOT NULL DEFAULT '',
    expires_at      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY(session_id, env)
);

CREATE INDEX IF NOT EXISTS icg_session_markers_expires_idx ON icg_session_markers(expires_at);

-- ---------------------------------------------------------------------------
-- Compliance runs (audit trail of policy evaluations)
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS icg_compliance_runs (
    id         TEXT        NOT NULL PRIMARY KEY,
    env        TEXT        NOT NULL,
    policy_id  TEXT        NOT NULL,
    entity_id  TEXT,
    status     TEXT        NOT NULL DEFAULT 'fail',
    detail     TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS icg_compliance_runs_env_idx ON icg_compliance_runs(env, created_at DESC);

-- ---------------------------------------------------------------------------
-- Seed: 20 GCP entity types + 10 relation types
-- Idempotent via ON CONFLICT DO NOTHING.
-- ---------------------------------------------------------------------------

INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('environment',       'Environment',           '{}'),
    ('project',           'GCP Project',           '{"environment"}'),
    ('service',           'Cloud Run Service',     '{"project"}'),
    ('service_account',   'Service Account',       '{"project"}'),
    ('secret',            'Secret Manager Secret', '{"project"}'),
    ('config_param',      'Parameter Manager Param','{"project"}'),
    ('bucket',            'GCS Bucket',            '{"project"}'),
    ('pubsub_topic',      'Pub/Sub Topic',         '{"project"}'),
    ('pubsub_subscription','Pub/Sub Subscription', '{"project"}'),
    ('vpc',               'VPC Network',           '{"project"}'),
    ('subnet',            'VPC Subnet',            '{"vpc"}'),
    ('vpc_connector',     'VPC Connector',         '{"vpc"}'),
    ('firewall_rule',     'Firewall Rule',         '{"vpc"}'),
    ('load_balancer',     'Load Balancer (URL Map)','{"project"}'),
    ('backend_service',   'Backend Service',       '{"project"}'),
    ('waf_policy',        'Cloud Armor WAF Policy','{"project"}'),
    ('artifact_registry', 'Artifact Registry Repo','{"project"}'),
    ('cloud_scheduler_job','Cloud Scheduler Job',  '{"project"}'),
    ('cloud_tasks_queue', 'Cloud Tasks Queue',     '{"project"}'),
    ('bigquery_dataset',  'BigQuery Dataset',      '{"project"}')
ON CONFLICT (id) DO NOTHING;

INSERT INTO icg_relation_types (id, label, from_types, to_types, cardinality) VALUES
    ('parent-of',         'Parent Of',             '{"environment","project","vpc"}', '{"project","service","vpc","subnet"}', 'one-to-many'),
    ('uses',              'Uses',                  '{"service","cloud_scheduler_job"}', '{"service_account","vpc_connector","secret","config_param","bucket","pubsub_topic","artifact_registry","backend_service"}', 'many-to-many'),
    ('depends-on',        'Depends On',            '{}',                              '{}',                                   'many-to-many'),
    ('routes-to',         'Routes To',             '{"load_balancer"}',               '{"backend_service"}',                  'one-to-many'),
    ('protected-by',      'Protected By',          '{"load_balancer","backend_service"}', '{"waf_policy"}',                  'many-to-one'),
    ('publishes-to',      'Publishes To',          '{"service"}',                     '{"pubsub_topic"}',                     'many-to-many'),
    ('subscribes-to',     'Subscribes To',         '{"service"}',                     '{"pubsub_subscription"}',              'many-to-many'),
    ('triggers',          'Triggers',              '{"cloud_scheduler_job"}',         '{"service","pubsub_topic"}',           'one-to-one'),
    ('member-of',         'Member Of',             '{"subnet","vpc_connector"}',      '{"vpc"}',                              'many-to-one'),
    ('stores-in',         'Stores In',             '{"service"}',                     '{"bucket","bigquery_dataset"}',        'many-to-many')
ON CONFLICT (id) DO NOTHING;
