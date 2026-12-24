-- 0088_icg_policies.up.sql
-- ICG W2-1: policy storage for compliance evaluation engine.

CREATE TABLE IF NOT EXISTS icg_policies (
    id          TEXT        PRIMARY KEY,
    domain      TEXT        NOT NULL CHECK (domain IN ('iam','networking','secrets','config','storage','compute')),
    severity    TEXT        NOT NULL CHECK (severity IN ('violation','warning')),
    rule        JSONB       NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    active      BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_icg_policies_domain  ON icg_policies (domain);
CREATE INDEX IF NOT EXISTS idx_icg_policies_active  ON icg_policies (active);

-- Seed: 6 default GCP compliance policies (ON CONFLICT DO NOTHING for idempotency).

INSERT INTO icg_policies (id, domain, severity, rule, description) VALUES
(
    'service-must-use-sa',
    'iam',
    'violation',
    '{"for_type":"cloud_run_service","condition":"metadata.service_account != null && metadata.service_account != \"\"","message":"Cloud Run service must specify a dedicated service account (not default compute SA)"}',
    'Each Cloud Run service must be bound to a dedicated service account — not the default Compute Engine SA.'
),
(
    'prod-service-must-use-vpc',
    'networking',
    'violation',
    '{"for_type":"cloud_run_service","env_filter":"prod","condition":"metadata.vpc_connector != null && metadata.vpc_connector != \"\"","message":"Production Cloud Run services must be connected to a VPC connector"}',
    'All services running in production must connect to the VPC via a VPC Access Connector.'
),
(
    'waf-required-non-dev',
    'networking',
    'warning',
    '{"check":"must_have_relation","for_type":"load_balancer","env_exclude":"dev","must_have_relation":"protected_by","message":"Non-dev load balancers should be protected by Cloud Armor (WAF)"}',
    'Load balancers in staging and production environments must have a Cloud Armor policy attached.'
),
(
    'no-cross-env-iam',
    'iam',
    'violation',
    '{"check":"must_have_relation","for_type":"iam_binding","condition":"from_env == to_env","message":"IAM bindings must not cross environment boundaries"}',
    'Service accounts from one environment must not be granted roles on resources in a different environment.'
),
(
    'cross-env-schema-parity',
    'config',
    'warning',
    '{"check":"schema_parity","entity_types":["cloud_run_service","cloud_sql_instance"],"reference_env":"prod","message":"Service configuration schema must be consistent across environments"}',
    'The set of config keys declared for a service in staging must match the keys declared in production.'
),
(
    'secret-not-as-config-param',
    'secrets',
    'violation',
    '{"for_type":"config_key","condition":"!metadata.is_secret_ref && metadata.value_pattern != null && metadata.value_pattern matches \"(?i)(password|secret|key|token|credential)\"","message":"Config parameter with secret-like name must use Secret Manager reference, not plaintext value"}',
    'Config parameters whose names suggest they hold credentials must be backed by Secret Manager, not stored as plain configuration values.'
)
ON CONFLICT (id) DO NOTHING;
