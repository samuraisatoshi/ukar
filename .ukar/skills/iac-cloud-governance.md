# iac-cloud-governance

---
description: IaC/Cloud governance — catalog, config-keys, GCP provisioning, drift detection, conformance authority
---

## Catalog

O catalog é a fonte canônica de verdade para env vars, secrets, parameters e credentials.

```
iac_config-upsert name="KEY" env="dev" value="..." secret=false  # registrar/atualizar
iac_config-promote env_from="dev" env_to="hml" name="KEY"        # promover entre envs
iac_config-parity                                                # checar paridade dev/hml/prd
iac_config-matrix                                               # matriz completa de valores
iac_config-dependency-map                                       # mapa de dependências
```

Guardrails: nunca aceitar value de secret em plain text. Usar env var ou .env como fonte.

## Config Keys

- `Secret=true` → provisionado via `iac_secret-seed` no GCP Secret Manager
- `Secret=false, Value!=''` → provisionado via `iac_param-seed` no GCP Parameter Manager

```
iac_secret-seed env="prd" project="my-proj" dry_run=true   # previsar criação de secrets
iac_secret-seed env="prd" project="my-proj" dry_run=false  # criar secrets ausentes
iac_param-seed  env="prd" project="my-proj" dry_run=false  # criar params ausentes
```

Resultados possíveis: `created`, `already_exists`, `would_create` (dry_run), `error`.

## GCP Provisioning

```
gcp-resource-create type="storage.bucket" name="..." project="..."
gcp-resource-list   type="storage.bucket" project="..."
gcp-iam-bind        member="serviceAccount:sa@proj.iam..." role="roles/..." resource="..."
gcp-region-advisor  workload="api" latency="low"               # recomendação de região
infra-region-advisor                                            # comparativo multi-cloud
```

Regra: nunca criar/deletar recursos sem card em `doing`. Ambiente incerto = tratar como produção.

## Drift Detection

```
iac_drift-detect domain="payments"                # detectar drift no domínio
iac_drift-latest domain="payments"                # último relatório de drift
iac_domain-plan  name="payments"                  # plan de reconciliação
iac_domain-list                                   # listar domínios IaC registrados
iac_domain-init  name="payments" provider="gcp"   # registrar novo domínio
```

## Conformance R1–R5

```
domainmap_conformance-check                        # validar R1-R5 em todos os domínios
domainmap_conformance-check domain="payments"      # domínio específico
iac_fence-audit                                    # auditoria de fence IaC
iac_mutable-fields-audit                           # campos mutáveis sem controle
```

R1: todo service tem domain IaC. R2: sem drift ativo. R3: config parity dev/hml/prd.
R4: todos os secrets em SM. R5: SA com least-privilege.

## Tools MCP

- `ukar-infra`: `iac_config-*`, `iac_domain-*`, `iac_drift-*`, `iac_secret-seed`, `iac_param-seed`
- `ukar-infra`: `gcp-resource-*`, `gcp-iam-bind`, `gcp-region-advisor`
- `ukar-code`: `domainmap_conformance-check`
- Oracle: `rag_oracle-search query="iac" domain="tools"`

