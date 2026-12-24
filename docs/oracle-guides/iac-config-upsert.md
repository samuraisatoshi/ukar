title: "iac.config-upsert - Create or update a configuration key for an environment"
namespace: oracle
domain: tools
tags: [iac, config, upsert, secret, environment]
related_tools: [iac.config-manage, iac.config-schema-init, iac.config-schema-sync, iac.config-dependency-map, iac.workspace-new]
search_phrases:
  - "how to insert or update an environment configuration via API"
  - "upsert an iac configuration key"
  - "store a secret value in iac configuration"
  - "endpoint to create or update iac config"

## iac-config-upsert
The `iac.config-upsert` tool exposes the HTTP endpoint `POST /tools/iac.config-upsert`.
It accepts a JSON payload that defines a configuration key (`name`) inside an environment (`env`).
If `secret` is `true`, the core masks the stored value.
If the key already exists, the handler updates it. Otherwise, it creates a new key.
The `handleConfigUpsert` handler implements the exact update and masking behavior.

## iac-config-upsert-parameters
- **name**
  - Type: string
  - Required: Yes
  - Identifier of the configuration key to create or update.

- **env**
  - Type: `envSchema` (defined in another module)
  - Required: Yes
  - Target environment, such as `development`, `staging`, or `production`.

- **value**
  - Type: string
  - Required: No
  - Configuration value. You can omit it when `secret` is `true` if another process manages the secret internally.

- **secret**
  - Type: boolean
  - Required: No
  - Marks the value as a secret. When `true`, the core stores a masked value.

## iac-config-upsert-example
```bash
curl -X POST https://api.example.com/tools/iac.config-upsert \
  -H "Content-Type: application/json" \
  -d '{
    "name": "database.password",
    "env": "production",
    "value": "s3cr3tP@ss",
    "secret": true
}'
```

**Expected response:** The source excerpt does not specify the exact response schema.
Typical responses return `200 OK` or `201 Created` with a JSON body containing the created or updated record.

## iac-config-upsert-errors
The source excerpt defines no specific error codes.
The validation framework uses `inputSchema` to return validation errors for missing mandatory fields or wrong types.

## iac-config-upsert-antipatterns
- **Do not omit `name` or `env`.** The `inputSchema` marks both fields as mandatory, so validation rejects the request.
- **Do not send `secret: true` without `value`.** The source does not guarantee empty-secret handling. Omitting `value` can cause an error or store an empty secret.
- **Do not pass incompatible types.** Numbers or objects for string fields (`name`, `value`) cause a validation error.
- **Do not store sensitive values without `secret: true`.** If you omit `secret` or set it to `false`, the core stores plain text and can expose sensitive data.
