title: "iac.secret-seed - List secret ConfigKeys for an env and create empty Secret Manager secrets"
namespace: oracle
domain: tools
tags: [iac, secret, seed, gcp, env, project, dry_run]
related_tools: [iac.param-seed]
search_phrases:
  - "how to create empty GCP Secret Manager secrets for an environment with iac.secret-seed"
  - "what does the iac.secret-seed tool do in the Ukar API"
  - "how to list secret config keys and create placeholder secrets with iac.secret-seed"
  - "how to run iac.secret-seed in dry-run mode to preview secret creation"

## iac-secret-seed
The `iac.secret-seed` tool lists configuration keys with `secret:true` for an environment.
It creates an empty secret in Google Cloud Secret Manager for each key.
It creates only the secret name and stores no payload or version.

This operation is create-only and never overwrites existing secrets.
The tool returns the count of new empty secrets as `created:N`.
By default, it creates real secrets. Set `dry_run=true` to preview the count without creating secrets.

## iac-secret-seed-parameters
| Parameter | Type | Required | Default | Description |
|-----------|------|----------|---------|-------------|
| `env` | object (`envSchema`) | Yes | - | Target environment whose secret config keys the tool processes. |
| `project` | string | Yes | - | GCP project ID where the tool creates empty secrets. |
| `dry_run` | boolean | No | `false` | When `true`, the tool previews creation and returns the count without creating secrets. |

## iac-secret-seed-example
```bash
curl -X POST http://localhost:8080/tools/iac.secret-seed \
  -H "Content-Type: application/json" \
  -d '{
        "env": { "name": "prod", "region": "us-central1" },
        "project": "my-gcp-project",
        "dry_run": true
      }'
```

**Expected response (dry-run):**
```json
{
  "created": 5,
  "detail": "Dry run – no secrets were actually created."
}
```

```bash
curl -X POST http://localhost:8080/tools/iac.secret-seed \
  -H "Content-Type: application/json" \
  -d '{
        "env": { "name": "prod", "region": "us-central1" },
        "project": "my-gcp-project"
      }'
```

**Expected response (real run):**
```json
{
  "created": 5,
  "detail": "Empty Secret Manager secrets have been provisioned."
}
```

## iac-secret-seed-errors
The source code defines no explicit error responses for this endpoint.
The HTTP framework returns generic errors, such as `400` for malformed JSON and `500` for internal failures.

## iac-secret-seed-antipatterns
- **Do not omit `env` or `project`.** Schema validation rejects the request before the handler runs.
- **Do not assume new secrets hold usable values.** The tool creates only empty shells. Reads fail until another process writes the real secret value.
- **Do not assume `dry_run` defaults to `true`.** Its default is `false`. If you omit `dry_run:true`, the tool creates real secrets.
- **Do not run without GCP IAM permissions.** The handler runs no permission check. Secret creation fails with a GCP error.
