-- CD-ICG-PROTECTED-BY-RELATION-NAME-MISMATCH: fix wrong relation_type string
-- (underscore) in the seeded waf-required-non-dev policy — the canonical
-- relation type registered in icg_relation_types (migration 0087) is
-- 'protected-by' (hyphen), matching every other seeded relation type
-- (parent-of, uses, etc.). evaluator.go compares edge.RelationType ==
-- spec.MustHaveRelation by exact string equality, so the underscore variant
-- never matches a real edge — permanent false-negative in compliance-eval.
--
-- Migration 0088 is idempotent (ON CONFLICT DO NOTHING) so it never re-runs
-- on an already-provisioned database — this UPDATE is the only way to correct
-- rows already inserted there.
UPDATE icg_policies
SET rule = jsonb_set(rule, '{must_have_relation}', '"protected-by"'::jsonb)
WHERE id = 'waf-required-non-dev' AND rule->>'must_have_relation' = 'protected_by';
