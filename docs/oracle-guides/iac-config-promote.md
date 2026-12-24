title: "iac.config-promote — Copy a config key between environments"
namespace: oracle
domain: tools
tags: [iac, config, promote, environment]
related_tools: []
search_phrases:
  - "How do I copy a config key from one environment to another using Ukar?"
  - "Promote configuration between environments in iac tool"
  - "iac.config-promote usage example"

## iac-config-promote
The **iac.config-promote** tool is exposed as `POST /tools/iac.config-promote`.  
Its purpose, as declared in the TypeScript registration, is to **copy a configuration key from one environment to another**.  
The Go server registers the handler `h.handleConfigPromote` for this endpoint, but the internal implementation is not shown in the provided source.  
The tool is part of the larger IaC suite that includes config management, domain planning, drift detection, and visualization.

## iac-config-promote-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| **name** | string | yes | Identifier of the config key to be promoted. |
| **from** | environment (as defined by `envSchema`) | yes | Source environment from which the key is copied. |
| **to**   | environment (as defined by `envSchema`) | yes | Target environment to which the key is copied. |

All three fields are required by the input schema defined in the TypeScript registration.

## iac-config-promote-example
```bash
curl -X POST http://<host>/tools/iac.config-promote \
  -H "Content-Type: application/json" \
  -d '{
        "name": "database_url",
        "from": "dev",
        "to":   "prod"
      }'
```
*The response format is not defined in the supplied code; callers should handle whatever JSON or status code the handler returns.*

## iac-config-promote-errors
The provided source does not contain explicit error handling for this endpoint, so specific HTTP status codes or error messages cannot be listed.

## iac-config-promote-antipatterns
- **Omitting required fields** (`name`, `from`, or `to`) will fail the request validation because the input schema marks them as required.  
- **Providing malformed environment identifiers** may cause the underlying handler to reject the promotion, though the exact error response is not shown in the code.  

*These patterns are inferred from the mandatory nature of the declared input schema.*