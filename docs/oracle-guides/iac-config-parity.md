title: "iac.config-parity - Report cross-environment parity gaps"
namespace: oracle
domain: tools
tags: [iac, config, parity, environment, cross-environment]
related_tools: []
search_phrases:
  - "How can I find missing or divergent configuration keys between environments?"
  - "Show parity gaps across multiple environments in IAC"
  - "Which config keys are absent or different in my environments?"
  - "Compare secret key presence across envs"

## iac-config-parity
The **iac.config-parity** tool reports cross-environment parity gaps.
It checks the configuration of each environment in the request.
It finds keys missing in one environment or holding different values across environments.
For secret keys, it compares only key presence or absence and ignores secret values.

## iac-config-parity-parameters
| Name | Type | Required | Description |
|------|------|----------|-------------|
| `envs` | array of `envSchema` objects | **Yes** | Environments to compare. Each object must match `envSchema` (for example, workspace IDs and environment names). |

## iac-config-parity-example
```bash
curl -X POST http://localhost:8080/tools/iac.config-parity \
  -H "Content-Type: application/json" \
  -d '{
    "envs": [
      { "name": "dev", "workspace": "ws-dev" },
      { "name": "prod", "workspace": "ws-prod" }
    ]
  }'
```
**Expected response (JSON)**
A parity report listing missing keys and divergent values per environment.
The service implementation defines the exact JSON shape.

## iac-config-parity-errors
The source defines no explicit error codes.
The handler returns generic HTTP errors, such as 400 for invalid JSON or 500 for internal failures.

## iac-config-parity-antipatterns
- **Do not use an HTTP method other than POST.** The router registers this endpoint for `POST` only.
- **Do not omit the `envs` field.** The handler expects this array and rejects requests without it.
- **Do not send an empty `envs` array.** An empty array gives no data to compare.
- **Do not send malformed environment objects.** Fields that break `envSchema` cause validation errors.
