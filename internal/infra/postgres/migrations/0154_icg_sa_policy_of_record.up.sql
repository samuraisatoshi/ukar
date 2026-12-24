-- 0154 (CD-ICG-SA-POLICY-OF-RECORD): one policy of record for the account of a service entity.
-- It fails an empty account and the four legacy shared accounts, and it replaces the two v2 policies.
-- A second run inserts nothing. The v2 policies go off only when the v3 policy exists and is active.
INSERT INTO icg_policies (id, domain, severity, rule, description) VALUES
(
    'service-must-use-dedicated-sa-v3',
    'iam',
    'violation',
    '{"check":"metadata_not_in","for_type":"service","field":"service_account","required":true,"forbidden_values":["acme-api-service@acme-api-dev.iam.gserviceaccount.com","acme-api-service@acme-api-qa.iam.gserviceaccount.com","acme-api-service@acme-api-staging.iam.gserviceaccount.com","acme-api-service@acme-api-prod.iam.gserviceaccount.com"],"message":"A service must use a dedicated service account: the account is empty or it is the legacy shared account acme-api-service"}',
    'Policy of record for the account of a service entity (CD-ICG-SA-POLICY-OF-RECORD). It fails an empty account and the legacy shared account. It replaces service-must-use-sa-v2 and service-must-use-dedicated-sa-v2.'
)
ON CONFLICT (id) DO NOTHING;

UPDATE icg_policies SET active = false
    WHERE id IN ('service-must-use-sa-v2', 'service-must-use-dedicated-sa-v2')
    AND EXISTS (SELECT 1 FROM icg_policies WHERE id = 'service-must-use-dedicated-sa-v3' AND active);
