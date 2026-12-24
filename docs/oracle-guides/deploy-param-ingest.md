title: "deploy.param-ingest - deterministic ingest of a double-source parameter set into the iac_config registry"
namespace: oracle
domain: tools
tags: [deploy, param-ingest, iac, gcp, terraform, typescript]
related_tools: []
search_phrases:
  - "how to ingest parameters from seed and tf files using deploy.param-ingest"
  - "example API call for deploy.param-ingest"
  - "what deploy.param-ingest returns on validation failure"
  - "which parameters are required for deploy.param-ingest"

## deploy-param-ingest

`deploy.param-ingest` compares two file contents: required `parameter-seeds.ts` and optional `gcp-parameters.tf`. It returns a divergence report.

The response contains `entries`, `divergent`, `ts_only`, `tf_only`, `needs_source`, `prompts`, and `seed_plan`. `seed_plan` describes how to create new parameters in `iac_config`.

When `apply` is `true`, the tool writes one record per parameter and active promotion-ladder environment. It stores the materialized value and uses the derivation rule as `description`. Prompts store only `prompt-ref:path(#hash)` references. Raw prompt content never enters the registry.

## deploy-param-ingest-parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `seeds_ts` | string | Yes | Full content of `parameter-seeds.ts`. |
| `params_tf` | string | No | Full content of `gcp-parameters.tf`. |
| `envs` | array(string) | No | Target environments for materialization. Defaults to the workspace promotion ladder. |
| `apply` | boolean | No | If `true`, writes entries to `iac_config`. Defaults to `false` (report only). |
| `project` | string | No | Project ID used in `seed_plan`. Defaults to `acme-api-<env>`. |
| `prompt_hashes` | record(string -> string) | No | Optional map of parameter name to hash appended to `prompt-ref`. |

## deploy-param-ingest-example

```bash
curl -X POST http://localhost:8080/tools/deploy.param-ingest \
  -H "Content-Type: application/json" \
  -d '{
        "seeds_ts": "export const PARAM_A = \"valueA\"; // ...",
        "params_tf": "variable \"PARAM_A\" { default = \"valueA_tf\" }",
        "envs": ["dev", "prod"],
        "apply": false,
        "project": "my-gcp-project",
        "prompt_hashes": { "PARAM_A": "abc123def" }
      }'
```

**Expected response (simplified)**

```json
{
  "entries": [ /* parameters created or planned */ ],
  "divergent": [ /* names present in both files with different values */ ],
  "ts_only": [ /* parameters present only in seeds_ts */ ],
  "tf_only": [ /* parameters present only in params_tf */ ],
  "needs_source": [ /* parameters that require an extra source */ ],
  "prompts": [ /* generated prompt-ref references */ ],
  "seed_plan": { /* create-only, human-gated creation plan */ }
}
```

## deploy-param-ingest-errors

`deployErr` maps domain errors to these HTTP status codes:

| Condition | HTTP Status | Typical message |
| --- | --- | --- |
| Permission failure (`ErrForbidden` or `shared.ErrForbidden`) | 403 Forbidden | Unauthorized access |
| Resource not found (`deploy.ErrNotFound`) | 404 Not Found | Missing manifest or resource |
| Validation error, invalid manifest, or invalid env | 422 Unprocessable Entity | Body returns violation details |
| Unexpected internal error | 500 Internal Server Error | Generic server failure |

## deploy-param-ingest-antipatterns

| Incorrect usage | Why it fails |
| --- | --- |
| Omitting `seeds_ts` | `seeds_ts` is mandatory; the API returns 422. |
| Expecting TS vs. TF differences to merge silently | The tool only reports differences; it performs no automatic merge. |
| Setting `apply=true` without `params_tf` when TF has extra keys | `apply` writes only computed resources. Extra TF keys stay in `tf_only` without creation. |
| Passing empty `envs` or names outside the promotion ladder | The tool uses the default ladder. Unknown envs can cause `needs_source` or validation errors. |
| Passing `prompt_hashes` for names absent from `ts_only` or `divergent` | Hashes apply only to prompt references; the tool ignores other names. |

<!-- Provenance: Go (/internal/infra/httpapi/deploy/deploy.go) and TypeScript (/ukar-mcp/src/tools/deploy.ts) -->
