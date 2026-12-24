-- 0089_icg_policies_seed_w3.up.sql
-- ICG W3: seed 2 additional canonical GCP compliance policies.
-- Uses ON CONFLICT DO NOTHING for idempotency.

INSERT INTO icg_policies (id, domain, severity, rule, description) VALUES
(
    'bucket-no-legacy-project',
    'storage',
    'violation',
    '{"check":"metadata_not_contains","for_type":"bucket","field":"project","forbidden":"legacy-sandbox-project","message":"Bucket references a legacy GCP project (legacy-sandbox-project) — must use the canonical env project"}',
    'GCS buckets must not reference a legacy or personal GCP project in metadata.project.'
),
(
    'sa-least-privilege',
    'iam',
    'warning',
    '{"check":"metadata_not_in","for_type":"service_account","field":"role","forbidden_values":["roles/editor","roles/owner"],"message":"Service account has an overly permissive role (roles/editor or roles/owner) — use a custom role with least privilege"}',
    'Service accounts must not be granted editor or owner roles — violates the principle of least privilege.'
)
ON CONFLICT (id) DO NOTHING;
