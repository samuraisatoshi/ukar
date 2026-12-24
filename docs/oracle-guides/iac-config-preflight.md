title: "iac.config-preflight - List config problems for an environment before applying"
namespace: oracle
domain: tools
tags: [iac, config, preflight, validation]
related_tools: [iac.config-manage, iac.config-upsert, iac.config-matrix, iac.config-parity, iac.config-promote, iac.config-schema-init, iac.config-schema-sync]
search_phrases:
  - "How can I check config issues before applying IaC in a given environment?"
  - "What tool lists configuration problems for an environment in Ukar?"
  - "Pre-flight validation of IaC configs for a specific env"
  - "Run iac.config-preflight to see potential deployment errors"

## iac-config-preflight
`iac.config-preflight` is an HTTP POST endpoint (`/tools/iac.config-preflight`).
It checks the IaC configuration for one environment and reports problems before apply.
Go registers `IaCHandlers.handleConfigPreflight`, and TypeScript exposes it to the Ukar MCP server.

## iac-config-preflight-parameters
| Name | Type | Required | Description |
|------|------|----------|-------------|
| `env` | `envSchema` (defined in TypeScript source) | Yes | Target environment for pre-flight checks. Other files define `envSchema`. The JSON body must include `env`. |

If `env` is missing or breaks `envSchema`, input validation rejects the request.
The source snippet omits the exact error response.

## iac-config-preflight-example
```bash
curl -X POST http://localhost:8080/tools/iac.config-preflight \
  -H "Content-Type: application/json" \
  -d '{ "env": "prod" }'
```

Expected response: The endpoint returns a payload describing config problems for that environment.
The source files do not define the exact JSON shape.

## iac-config-preflight-errors
The source code lists no specific error responses for this tool.
Missing or invalid `env` fails schema validation and returns HTTP 400.

## iac-config-preflight-antipatterns
- **Do not omit the `env` field.** The input validator rejects requests without `env`.
- **Do not use the wrong HTTP method.** The router registers `POST` only. Other methods return 404 or method-not-allowed.
- **Do not send an invalid `env` object.** Check `envSchema` first so validation succeeds.

Note: This guide comes only from the Go registration code and TypeScript tool definition.
