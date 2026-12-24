# deploy-governance

---
description: Deploy governance — manifest lifecycle, pipeline gates, registry-first enforcement, reconcile authority
---

## Manifest

```
deploy_manifest-save service="svc" env="dev" image="gcr.io/proj/svc:v1"
deploy_manifest-get  service="svc" env="dev"
deploy_manifest-list env="dev"
deploy_manifest-validate service="svc" env="dev"    # valida schema + coerência
deploy_manifest-audit    service="svc" env="dev"    # auditoria completa
```

Env vars no manifest:
```
deploy_manifest-add-env-var service="svc" env="dev" key="KEY" value="val" secret=false
deploy_manifest-add-env-var service="svc" env="dev" key="DB_PASS" value="sm://proj/secret" secret=true
deploy_manifest-remove-env-var service="svc" env="dev" key="KEY"
```

## Registry-First

Antes de adicionar env var ao manifest: verificar se está no catalog IaC.
```
iac_config-dependency-map                          # ver dependências registradas
iac_config-upsert name="KEY" env="dev" ...        # registrar se ausente
# só então: deploy_manifest-add-env-var ...
```

Guardrail: env var secret=true no manifest DEVE ter valor como SM reference (`sm://project/secret-name`), nunca valor literal.

## Gates

```
deploy_gate-list  service="svc" env="dev"          # listar gates da pipeline
deploy_gate-pass  gate_id="gate-abc123"            # aprovar gate
deploy_gate-fail  gate_id="gate-abc123" reason="." # falhar gate com motivo
deploy_gate-skip  gate_id="gate-abc123" reason="." # skip (justificativa obrigatória)
deploy_gate-blocking service="svc" env="dev"       # gates que bloqueiam promoção
```

## Pipeline

```
deploy_pipeline-init    service="svc"               # inicializar pipeline
deploy_pipeline-status  service="svc" env="dev"    # status atual
deploy_pipeline-promote service="svc" env_from="dev" env_to="hml"  # promover
deploy_pipeline-rollback service="svc" env="dev" version="v1.2"   # rollback
deploy_pipeline-retry   service="svc" env="dev"    # retry falha
```

Rollback: ativar quando `deploy_gate-fail` repetido ou deploy_reconcile retorna erro em prd.
Nunca promover dev→prd direto. Sequência: dev→hml→staging→prd.

## Reconcile

```
deploy_preflight  service="svc" env="prd"           # verificação pré-deploy
deploy_reconcile  service="svc" env="prd"           # aplicar manifest via Cloud Run
deploy_infra-verify service="svc"                   # verificar infra pós-deploy
```

Reconcile requer: image não-vazia, gcloud no PATH, ADC configurado, workload=cloud-run.

## Tools MCP

- `ukar-infra`: `deploy_manifest-*`, `deploy_gate-*`, `deploy_pipeline-*`, `deploy_reconcile`, `deploy_preflight`
- `ukar-infra`: `deploy_infra-verify`, `deploy_generate-manifest`, `deploy_shell-generate`
- Oracle: `rag_oracle-search query="deploy" domain="tools"`

