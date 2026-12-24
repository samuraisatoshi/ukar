-- 0158 (CD-ICG-ENTITY-IDENTITY): the provider of each type and the canonical resource key of each entity, as a view. No row changes.
-- Rules: obsidian-vault/12-Scope-Docs/CD-ICG-ENTITY-IDENTITY.md. The provider rows equal providers in internal/ontology/tbox.yaml.
CREATE TABLE IF NOT EXISTS icg_type_providers (
    type_id  TEXT PRIMARY KEY,
    provider TEXT NOT NULL
);

INSERT INTO icg_type_providers (type_id, provider) VALUES
    ('api_service', 'gcp'), ('artifact_registry', 'gcp'), ('atlas_cluster', 'mongodb_atlas'), ('backend_service', 'gcp'),
    ('bigquery_dataset', 'gcp'), ('bucket', 'gcp'), ('cloud_build_trigger', 'gcp'), ('cloud_function', 'gcp'),
    ('cloud_router', 'gcp'), ('cloud_run_job', 'gcp'), ('cloud_scheduler_job', 'gcp'), ('cloud_sql_instance', 'gcp'),
    ('cloud_tasks_queue', 'gcp'), ('compute_instance', 'gcp'), ('config_param', 'gcp'), ('decommissioned_service', 'gcp'),
    ('dns_zone', 'gcp'), ('environment', 'ukar'), ('firebase_analytics', 'gcp'), ('firebase_app', 'gcp'),
    ('firebase_auth', 'gcp'), ('firebase_crashlytics', 'gcp'), ('firebase_hosting_site', 'gcp'), ('firebase_messaging', 'gcp'),
    ('firebase_rtdb', 'gcp'), ('firebase_storage', 'gcp'), ('firestore_database', 'gcp'), ('firewall_rule', 'gcp'),
    ('kms_key', 'gcp'), ('kms_keyring', 'gcp'), ('load_balancer', 'gcp'), ('log_sink', 'gcp'), ('nat', 'gcp'),
    ('network', 'gcp'), ('project', 'gcp'), ('pubsub_subscription', 'gcp'), ('pubsub_topic', 'gcp'), ('redis', 'gcp'),
    ('secret', 'gcp'), ('service', 'gcp'), ('service_account', 'gcp'), ('subnet', 'gcp'), ('vertex_endpoint', 'gcp'),
    ('vpc', 'gcp'), ('vpc_connector', 'gcp'), ('vpn_gateway', 'gcp'), ('vpn_tunnel', 'gcp'), ('waf_policy', 'gcp'),
    ('workflow', 'gcp')
ON CONFLICT (type_id) DO NOTHING;

-- A key joins entities only on full evidence. A consumer joins keys inside one workspace only.
CREATE OR REPLACE VIEW icg_resource_keys AS
WITH ev AS (
    SELECT e.workspace_id, e.id AS entity_id, e.type_id, tp.provider,
           btrim(e.name) AS name,
           lower(btrim(CASE WHEN jsonb_typeof(e.metadata->'email') = 'string' THEN e.metadata->>'email' END)) AS email,
           lower(coalesce(
               nullif(btrim(CASE WHEN jsonb_typeof(e.metadata->'project') = 'string' THEN e.metadata->>'project' END), ''),
               CASE WHEN p.type_id = 'project' THEN coalesce(
                   nullif(btrim(CASE WHEN jsonb_typeof(p.metadata->'project_id') = 'string' THEN p.metadata->>'project_id' END), ''),
                   nullif(btrim(CASE WHEN jsonb_typeof(p.metadata->'project') = 'string' THEN p.metadata->>'project' END), ''),
                   CASE WHEN btrim(p.name) ~ '^[a-z][a-z0-9-]{4,28}[a-z0-9]$' THEN btrim(p.name) END) END)) AS scope
    FROM icg_entities e
    LEFT JOIN icg_entities p ON p.workspace_id = e.workspace_id AND p.id = e.parent_id
    LEFT JOIN icg_type_providers tp ON tp.type_id = e.type_id
), k AS (
    SELECT ev.*,
           provider = 'gcp' AND type_id = 'service_account' AS is_gcp_sa,
           CASE WHEN email LIKE '%@%' THEN email
                WHEN name LIKE '%@%' THEN lower(name)
                WHEN name <> '' AND coalesce(scope, '') <> '' THEN lower(name) || '@' || scope || '.iam.gserviceaccount.com' END AS sa_email,
           (email LIKE '%@%' OR name LIKE '%@%') AS sa_has_email
    FROM ev
)
SELECT workspace_id, entity_id,
       CASE WHEN provider IS NULL THEN NULL
            WHEN is_gcp_sa THEN CASE WHEN sa_email IS NOT NULL THEN provider || '/global/service_account/' || sa_email END
            WHEN coalesce(scope, '') <> '' AND name <> '' THEN provider || '/' || scope || '/' || type_id || '/' || name END AS resource_key,
       CASE WHEN provider IS NULL THEN 'no_provider'
            WHEN is_gcp_sa THEN CASE WHEN sa_email IS NULL THEN 'no_scope'
                                     WHEN coalesce(sa_has_email, false) THEN 'email' ELSE 'short_name_and_project' END
            WHEN coalesce(scope, '') <> '' AND name <> '' THEN 'scope' ELSE 'no_scope' END AS reason
FROM k;
