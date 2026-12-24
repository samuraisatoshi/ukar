# security-governance

---
description: Security governance — credentials/ADC, OWASP Top 10, secret rotation, RBAC policy authority
---

## Credentials e ADC

GCP Application Default Credentials (ADC) = fonte autorizada. Nunca SA key JSON hardcoded.

Anti-padrões detectáveis:
- SA key JSON em repositório, .env ou log
- `GOOGLE_APPLICATION_CREDENTIALS` apontando para arquivo no repo
- Secret/token em plain text em env var no manifest
- Credential em comentário ou string literal no código

```
credential_status                                  # verificar estado das credenciais configuradas
credential_test  type="gcp" project="..."          # testar ADC ativo
credential_rotate secret_id="..." project="..."   # rotacionar secret no GCP SM
```

Masking obrigatório: qualquer valor de secret/token/key em output deve ser [MASKED] ou primeiros/últimos 4 chars.

## OWASP Top 10 (2021)

| # | Risco | Verificação rápida |
|---|-------|--------------------|
| A01 | Broken Access Control | RBAC aplicado? Princípio least-privilege? |
| A02 | Cryptographic Failures | TLS em trânsito? Secrets em SM, não em env? |
| A03 | Injection | Inputs validados? SQL parametrizado? No command injection? |
| A04 | Insecure Design | Threat model feito? DDD boundaries respeitados? |
| A05 | Security Misconfiguration | CORS restritivo? Defaults alterados? Debug off em prd? |
| A06 | Vulnerable Components | `go mod audit` / `npm audit` limpos? Deps pinadas? |
| A07 | Auth Failures | Session tokens seguros? Rate limiting em auth endpoints? |
| A08 | Software Integrity | Hashes verificados? Supply chain segura? |
| A09 | Logging Failures | Logs sem dados sensíveis? Auditoria ativa? |
| A10 | SSRF | URLs externas validadas? Allow-list de destinos? |

## Secret Rotation

```
# 1. Preview — ver o que seria criado
iac_secret-seed env="prd" project="my-proj" dry_run=true

# 2. Criar secrets ausentes
iac_secret-seed env="prd" project="my-proj" dry_run=false

# 3. Rotacionar secret existente
credential_rotate secret_id="DB_PASSWORD" project="my-proj"

# 4. Atualizar manifest com nova referência SM
deploy_manifest-add-env-var service="svc" env="prd" key="DB_PASSWORD" \
  value="projects/my-proj/secrets/DB_PASSWORD" secret=true
```

Após rotação: deploy_pipeline-promote para propagar. Verificar com credential_status.

## RBAC

```
rbac_policy-audit    workspace="UKAR"  # auditoria completa
rbac_policy-show     role="developer"                       # ver política atual
rbac_policy-update   role="developer" permissions=[...]    # atualizar
rbac_policy-validate                                        # validar consistência
```

Princípio least-privilege: cada SA/agent tem só as permissões mínimas necessárias.
Nunca `roles/owner` ou `roles/editor` em SA de serviço.

## Tools MCP

- `ukar-security`: `rbac_policy-*`
- `ukar-infra`: `credential_*`, `iac_secret-seed`, `gcp-iam-bind`
- `ukar-code`: `domainmap_conformance-check` (R5 least-privilege)
- Oracle: `rag_oracle-search query="security" domain="tools"`

