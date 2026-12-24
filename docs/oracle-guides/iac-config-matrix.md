title: "iac.config-matrix - Return the config key by environment matrix for the given envs."
namespace: oracle
domain: tools
tags: [iac, config, matrix, environment]
related_tools: [iac.config-manage, iac.config-upsert, iac.config-parity, iac.config-promote, iac.config-preflight]
search_phrases:
  - "How can I get a matrix of config keys per environment?"
  - "Give me the config-environment matrix for a list of environments."
  - "What is the iac.config-matrix tool and how do I use it?"
  - "Retrieve config matrix for specified envs via Ukar."

## iac-config-matrix
The **iac.config-matrix** tool returns a matrix that maps config keys to environments.
It accepts a list of environment objects.
It outputs a cross-reference of config keys across each environment.

## iac-config-matrix-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `envs` | array of `envSchema` objects | **Yes** | Environments for the config matrix. Other files define `envSchema`; this tool requires the array. |

## iac-config-matrix-example
```bash
curl -X POST http://localhost:8080/tools/iac.config-matrix \
  -H "Content-Type: application/json" \
  -d '{
    "envs": [
      { "name": "dev", "region": "us-west1" },
      { "name": "prod", "region": "us-east1" }
    ]
  }'
```
Expected response: JSON showing the config key-by-environment matrix.
Internal code defines the exact fields; the source snippet does not list them.

## iac-config-matrix-errors
The source code defines no explicit error responses for this endpoint.
No specific HTTP status codes or error messages appear in the source.

## iac-config-matrix-antipatterns
- **Do not omit the `envs` array.** The handler expects `envs`. Omitting it causes a validation failure or internal error.
- **Do not send malformed environment objects.** The snippet skips `envSchema` validation. Invalid objects can produce empty or unexpected output.
- **Do not assume a fixed response shape.** Check the actual response at runtime.
