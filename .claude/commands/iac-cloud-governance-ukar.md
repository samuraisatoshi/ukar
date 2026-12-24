# iac-cloud-governance-ukar

IaC/Cloud governance authority for $ARGUMENTS.

If $ARGUMENTS is empty or "status":
1. Call `iac_config-parity` to check config parity across dev/hml/prd
2. Call `iac_drift-latest` for recent drift reports (if domain known)
3. Report: parity gaps, active drifts, conformance status

If $ARGUMENTS is "seed ENV PROJECT" (e.g. "seed prd my-proj"):
1. Extract env and project from args
2. Call `iac_secret-seed env="ENV" project="PROJECT" dry_run=true` — preview
3. Report what would be created, then ask for confirmation before dry_run=false
4. After confirmation: `iac_secret-seed ... dry_run=false` and `iac_param-seed ... dry_run=false`

If $ARGUMENTS is "drift DOMAIN":
1. Call `iac_drift-detect domain="DOMAIN"`
2. Call `iac_domain-plan name="DOMAIN"` to see reconciliation steps
3. Report drift items and recommended actions

If $ARGUMENTS is "conformance" or "audit":
1. Call `domainmap_conformance-check` for full R1-R5 audit
2. Call `iac_fence-audit` for fence violations
3. Report findings ranked by severity

If $ARGUMENTS contains a config key name (e.g. "DB_HOST"):
1. Call `iac_config-matrix` filtered by the key
2. Report values across all envs, highlight missing or mismatched

## Authority

This skill has authority over:
- IaC catalog: config key registration, promotion, parity
- GCP secret/param seeding (dry_run first, always)
- GCP resource provisioning and IAM binding
- Drift detection and domain conformance (R1-R5)
- Config dependency mapping before manifest changes

## Guardrails

Baseline: ver `ukar://agents` (nunca criar/modificar recursos sem card em doing).
Específico deste domínio:
- Never accept secret values in plain text — use env var or .env as source
- Treat any uncertain environment as production
- Dry_run=true before any destructive seed operation
- Registry-first: all env vars must be in catalog before manifest

