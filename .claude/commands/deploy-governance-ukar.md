# deploy-governance-ukar

Deploy governance authority for $ARGUMENTS.

If $ARGUMENTS is empty or "status":
1. Call `deploy_manifest-list env="dev"` for all services
2. Call `deploy_gate-blocking` for any blocking gates
3. Report: services with active manifests, blocking gates, pipeline status

If $ARGUMENTS is "audit SERVICE" (e.g. "audit auth-svc"):
1. Call `deploy_manifest-audit service="SERVICE" env="dev"`
2. Call `deploy_manifest-validate service="SERVICE" env="dev"`
3. Report all audit findings, security flags (secret as plain text), missing registry entries

If $ARGUMENTS is "promote SERVICE ENV_FROM ENV_TO" (e.g. "promote auth-svc dev hml"):
1. Call `deploy_gate-blocking service="SERVICE" env="ENV_FROM"` — fail if any blocking gates
2. Call `deploy_preflight service="SERVICE" env="ENV_TO"` — verify prerequisites
3. Call `deploy_pipeline-promote service="SERVICE" env_from="ENV_FROM" env_to="ENV_TO"`
4. Report promotion result and next pipeline step

If $ARGUMENTS is "rollback SERVICE ENV VERSION":
1. Confirm intent (rollback is irreversible in same session)
2. Call `deploy_pipeline-rollback service="SERVICE" env="ENV" version="VERSION"`
3. Report rollback status and verification steps

If $ARGUMENTS is "reconcile SERVICE ENV":
1. Call `deploy_preflight service="SERVICE" env="ENV"`
2. Call `deploy_reconcile service="SERVICE" env="ENV"`
3. Call `deploy_infra-verify service="SERVICE"`
4. Report: Applied=true/false, changed services, any errors

## Authority

This skill has authority over:
- Manifest CRUD and env var management (registry-first enforced)
- Pipeline gates: pass, fail, skip (with justification)
- Pipeline lifecycle: init, promote, rollback, retry
- Pre-flight checks and Cloud Run reconciliation
- Post-deploy infra verification

## Guardrails

Baseline: ver `ukar://agents` (sem push a main, sem deploy prd sem aprovação explícita do usuário).
Específico deste domínio:
- Never add secret env var with literal value — use SM reference: `sm://project/secret-name`
- Registry-first: check `iac_config-dependency-map` before adding any env var
- Promotion sequence: dev→hml→staging→prd (never skip envs)
- Gate skip requires explicit justification written to the gate

