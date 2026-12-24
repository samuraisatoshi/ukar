-- 0156 (CD-ICG-SUBSUMPTION): the ICG TBox overlay from internal/ontology/tbox.yaml version 1. It changes no existing row.
-- Rules: obsidian-vault/12-Scope-Docs/CD-ICG-SUBSUMPTION.md.
CREATE TABLE IF NOT EXISTS icg_classes (
    id           TEXT PRIMARY KEY,
    parent_id    TEXT REFERENCES icg_classes(id),
    abstract     BOOLEAN NOT NULL,
    tbox_version INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS icg_type_classes (
    type_id  TEXT PRIMARY KEY,
    class_id TEXT NOT NULL REFERENCES icg_classes(id)
);

CREATE TABLE IF NOT EXISTS icg_relation_classes (
    id              TEXT PRIMARY KEY,
    parent_relation TEXT NOT NULL
);

INSERT INTO icg_classes (id, parent_id, abstract, tbox_version) VALUES
    ('resource', NULL, true, 1),
    ('datastore', 'resource', true, 1),
    ('secret_store', 'resource', true, 1),
    ('identity', 'resource', true, 1),
    ('endpoint', 'resource', true, 1),
    ('compute_workload', 'resource', true, 1),
    ('network_boundary', 'resource', true, 1),
    ('messaging', 'resource', true, 1),
    ('configuration', 'resource', true, 1),
    ('observability', 'resource', true, 1),
    ('container', 'resource', true, 1),
    ('artifact_store', 'resource', true, 1),
    ('client_app', 'resource', true, 1),
    ('trigger', 'resource', true, 1),
    ('retired', 'resource', true, 1)
ON CONFLICT (id) DO NOTHING;

INSERT INTO icg_type_classes (type_id, class_id) VALUES
    ('api_service', 'endpoint'),
    ('artifact_registry', 'artifact_store'),
    ('atlas_cluster', 'datastore'),
    ('backend_service', 'endpoint'),
    ('bigquery_dataset', 'datastore'),
    ('bucket', 'datastore'),
    ('cloud_build_trigger', 'trigger'),
    ('cloud_function', 'compute_workload'),
    ('cloud_router', 'network_boundary'),
    ('cloud_run_job', 'compute_workload'),
    ('cloud_scheduler_job', 'trigger'),
    ('cloud_sql_instance', 'datastore'),
    ('cloud_tasks_queue', 'messaging'),
    ('compute_instance', 'compute_workload'),
    ('config_param', 'configuration'),
    ('decommissioned_service', 'retired'),
    ('dns_zone', 'endpoint'),
    ('environment', 'container'),
    ('firebase_analytics', 'observability'),
    ('firebase_app', 'client_app'),
    ('firebase_auth', 'identity'),
    ('firebase_crashlytics', 'observability'),
    ('firebase_hosting_site', 'endpoint'),
    ('firebase_messaging', 'messaging'),
    ('firebase_rtdb', 'datastore'),
    ('firebase_storage', 'datastore'),
    ('firestore_database', 'datastore'),
    ('firewall_rule', 'network_boundary'),
    ('kms_key', 'secret_store'),
    ('kms_keyring', 'secret_store'),
    ('load_balancer', 'endpoint'),
    ('log_sink', 'observability'),
    ('nat', 'network_boundary'),
    ('network', 'network_boundary'),
    ('project', 'container'),
    ('pubsub_subscription', 'messaging'),
    ('pubsub_topic', 'messaging'),
    ('redis', 'datastore'),
    ('secret', 'secret_store'),
    ('service', 'compute_workload'),
    ('service_account', 'identity'),
    ('subnet', 'network_boundary'),
    ('vertex_endpoint', 'endpoint'),
    ('vpc', 'network_boundary'),
    ('vpc_connector', 'network_boundary'),
    ('vpn_gateway', 'network_boundary'),
    ('vpn_tunnel', 'network_boundary'),
    ('waf_policy', 'network_boundary'),
    ('workflow', 'compute_workload')
ON CONFLICT (type_id) DO NOTHING;

INSERT INTO icg_relation_classes (id, parent_relation) VALUES
    ('runs_as', 'uses'),
    ('reads_secret', 'uses'),
    ('connects_via', 'uses'),
    ('accesses_data', 'uses')
ON CONFLICT (id) DO NOTHING;

-- New entity types are new rows. An existing row with the same id stays as it is.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('cloud_sql_instance', 'Cloud SQL Instance', '{project}'),
    ('firebase_rtdb', 'Firebase Realtime Database', '{project}'),
    ('firebase_storage', 'Cloud Storage for Firebase', '{project}')
ON CONFLICT (id) DO NOTHING;
