UPDATE icg_policies
SET rule = jsonb_set(rule, '{must_have_relation}', '"protected_by"'::jsonb)
WHERE id = 'waf-required-non-dev' AND rule->>'must_have_relation' = 'protected-by';
