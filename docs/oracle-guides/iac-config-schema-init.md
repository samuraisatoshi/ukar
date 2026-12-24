title: "iac.config-schema-init - Initialize a schema governance JSON file for an IaC domain"
namespace: oracle
domain: tools
tags: [iac, config, schema, init, governance]
related_tools: []
search_phrases:
  - "how to create the IaC configuration schema governance file"
  - "initialize schema governance for an IaC domain via API"
  - "which endpoint initializes the IaC configuration schema"
  - "iac config schema init parameters"

## iac-config-schema-init
The `iac.config-schema-init` tool creates a schema governance JSON file for an IaC domain.
The HTTP endpoint is `POST /tools/iac.config-schema-init`.
The request payload specifies the domain, the workspace directory, and an optional list of seed key names.
On success, the endpoint returns a JSON object with `ok` and the `path` to the generated schema file.

## iac-config-schema-init-parameters
| Name | Type | Required | Notes |
|------|------|----------|-------|
| `domain` | string | Yes | Name of the IaC domain for the new schema file. |
| `workspace_dir` | string | Yes | Workspace directory where the handler writes the schema file. |
| `keys` | array of string | No | Optional list of seed key names. If you omit it, the handler creates a schema with no seed keys. |

## iac-config-schema-init-example
```bash
curl -X POST http://localhost:8080/tools/iac.config-schema-init \
  -H "Content-Type: application/json" \
  -d '{
        "domain": "payment-service",
        "workspace_dir": "/tmp/workspaces/payments",
        "keys": ["api_key", "db_password"]
      }'
```

**Expected response (success):**
```json
{
  "ok": true,
  "path": "/tmp/workspaces/payments/payment-service-schema.json"
}
```

## iac-config-schema-init-errors
The source fragment defines no custom error codes.
The framework validation layer generates input validation errors for missing fields or wrong types.

## iac-config-schema-init-antipatterns
- **Do not omit `domain` or `workspace_dir`.** The `inputSchema` marks both fields as mandatory. Validation fails before the handler runs.
- **Do not supply non-string values in `keys`.** The schema requires an array of strings. Other types cause a validation error.
- **Do not use missing or read-only workspace paths.** The handler writes the schema file to disk. A missing or read-only directory causes a filesystem I/O error.
- **Do not reuse the same path for multiple domains without a new file name.** This overwrites existing schema files and deletes previous governance data.
