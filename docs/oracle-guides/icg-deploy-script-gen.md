title: "icg.deploy-script-gen — Generate a deploy script from compiled ICG artifacts."
namespace: oracle
domain: tools
tags: [icg, deploy, script, generation]
related_tools: []
search_phrases:
  - "How to generate a deploy script with icg"
  - "icg deploy script generation tool"
  - "Generate an ICG deploy script in cloudbuild format"
  - "Error when calling icg.deploy-script-gen API"

## icg-deploy-script-gen
The `icg.deploy-script-gen` tool uses HTTP `POST /tools/icg.deploy-script-gen`.
It forwards the request to `DeployScriptGen(ctx, env, format)`.
On success, it returns `DeployScriptResult` as JSON with HTTP `201 Created`.

The request accepts two JSON fields:
- `env` (string, required): target environment for the deploy script.
- `output_format` (string, optional): `"cloudbuild"` (default), `"shell"`, or `"gcloud"`.

There is no `"terraform"` format and no `dryRun` or plan-only mode.
Every terraform format produces a full plan-then-apply flow.

Both `shell` and `cloudbuild` always run `terraform plan -out=<file>` and apply that exact saved plan.
They never run a bare `terraform apply`, in any environment.
Older versions saved the plan only for `env=="prod"`, which broke `cloudbuild` applies in other environments.

The review gate differs by format:
- `shell`: prints the plan, then asks for `y` or `yes` with `read -p`. In `prod`, it also stops automatically if the plan destroys any resource.
- `cloudbuild`: has no interactive terminal, so it stops automatically if the plan destroys any resource in any environment.
- `gcloud`: seeds Secret Manager values only and never runs terraform, so the review gate does not apply.

## icg-deploy-script-gen-parameters
| Parameter | Type | Required | Default | Behavior if missing or invalid |
| --- | --- | --- | --- | --- |
| `env` | string | Yes | - | Returns HTTP 400 with `"env is required"`. |
| `output_format` | string | No | `"cloudbuild"` | Uses `"cloudbuild"` when omitted. Invalid values return `icgapp.ErrInvalidFormat` and HTTP 400. |

## icg-deploy-script-gen-example
### Request
```bash
curl -X POST http://localhost:8080/tools/icg.deploy-script-gen \
  -H "Content-Type: application/json" \
  -d '{
        "env": "production",
        "output_format": "shell"
      }'
```

Response (HTTP 201 Created):
```json
{
  // fields from icgapp.DeployScriptResult, returned unchanged
}
```

### Request without `output_format`
The handler defaults `output_format` to `"cloudbuild"`.
```bash
curl -X POST http://localhost:8080/tools/icg.deploy-script-gen \
  -H "Content-Type: application/json" \
  -d '{"env":"staging"}'
```

## icg-deploy-script-gen-errors
| Condition | HTTP status | Message |
| --- | --- | --- |
| `env` missing or empty | 400 Bad Request | `"env is required"` |
| Unsupported `output_format` (`icgapp.ErrInvalidFormat`) | 400 Bad Request | Service error message (`err.Error()`). |
| Other internal service error | 500 Internal Server Error | Service error message (`err.Error()`). |
| Invalid JSON payload | 400 Bad Request | Message from `httputil.DecodeJSON`. |

## icg-deploy-script-gen-antipatterns
- Do not omit `env`. The handler returns HTTP 400 and never calls the service.
- Do not send an unsupported `output_format`. Use a valid value from `icgapp.DeployFormat`, or the service returns HTTP 400.
- Do not expect HTTP 200 OK. Success returns HTTP 201 Created.
- Do not send unknown JSON fields. The decoder ignores them, which can hide client mistakes.
