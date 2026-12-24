title: "iac.config-schema-sync - Validate a runtime config map against the domain schema"
namespace: oracle
domain: tools
tags: [iac, config, schema, validation, runtime, sync]
related_tools: [iac.config-schema-init, iac.config-manage, iac.config-upsert, iac.config-matrix]
search_phrases:
  - "how to validate iac config against domain schema"
  - "sync runtime config map with iac schema"
  - "missing required keys in iac configuration"
  - "check unknown keys in iac config"

## iac-config-schema-sync
The `iac.config-schema-sync` tool validates a runtime configuration map against a domain schema.
It checks for missing mandatory keys and unknown keys outside the schema.
The tool returns a JSON object with `ok`, the checked `path`, and a list of validation `issues`.

## iac-config-schema-sync-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `domain` | string | Yes | Domain name whose schema the tool uses for validation. |
| `workspace_dir` | string | Yes | Workspace directory for the validation run. The request derives it from the effective workspace. |
| `config` | record<string, string> (key to value map) | No | Optional runtime configuration map. Every key and every value must be a string. |

If you omit `config`, the tool checks only that the domain and workspace exist. It runs no key-value checks.

## iac-config-schema-sync-example
```bash
curl -X POST http://localhost:8080/tools/iac.config-schema-sync \
  -H "Content-Type: application/json" \
  -d '{
        "domain": "myapp",
        "workspace_dir": "/tmp/ws123",
        "config": {
          "DATABASE_URL": "postgres://user:pass@host/db",
          "CACHE_TTL": "300"
        }
      }'
```

**Expected response (JSON):**
```json
{
  "ok": true,
  "path": "/tmp/ws123",
  "issues": []
}
```

If validation finds problems, the tool sets `ok` to `false`.
The `issues` array then contains objects that describe each problem, such as a missing mandatory key or an unknown key.

## iac-config-schema-sync-errors
The source code defines no explicit error responses for this endpoint.
The HTTP framework returns generic HTTP errors, such as `400` for malformed JSON and `500` for internal failures.

## iac-config-schema-sync-antipatterns
- **Do not omit mandatory fields.** Leaving `domain` or `workspace_dir` out causes input validation to reject the request.
- **Do not pass non-string values in `config`.** Numbers, booleans, and nested objects violate `record<string, string>` and cause validation failures.
- **Do not send an empty `config` when mandatory keys exist.** An empty `config` map triggers missing-key issues.
- **Do not use a wrong `workspace_dir` path.** A path for a missing workspace can cause runtime errors outside validation logic.
