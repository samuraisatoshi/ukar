---
title: "deploy-env-config-model - shared env-level config (iac_config) vs. service-specific config (deploy_manifest) and merge rule (EP-117)"
domain: tools
tags: [deploy, iac_config, deploy_manifest, env-var, env-level, service-specific, shared-config, merge, override, ep-117, governance, bulk]
related_tools: [iac_config-manage, deploy_manifest-add-env-var, deploy_manifest-parity, deploy_manifest-consumer-parity, deploy_preflight]
search_phrases:
  - where to declare an env var shared across multiple services in the same environment
  - iac_config vs deploy_manifest which tool to use for an environment variable
  - how to populate many env vars across many services without thousands of calls
  - where to store a single source for an env var shared by all services in an env
  - deploy_manifest only stores per-service env vars not environment-level config
  - how to add multiple env vars in one call with bulk env_vars array
  - merge rule for env-level base config with service override
  - canonical deploy configuration model for env-level and service-specific layers
  - where to declare a secret shared across services
  - why not repeat the same variable in each service manifest
---

## deploy-env-config-model

The canonical model (EP-117) uses two layers with one source per layer. Shared env-level config lives in `iac_config`. It applies to all services in an environment, such as project endpoints, regions, global flags, and common secrets. Declare each shared key once through `iac_config-manage` with `env` scope.

Service-specific config lives in `deploy_manifest` for that service. It covers keys that differ per service, such as service secrets, overrides, and feature flags. Declare these keys through `deploy_manifest-add-env-var`.

The Ukar manifest is per-service. It holds `service`, `env_vars`, and `services` (backing dependencies). No env-level manifest exists across all services.

The final configuration merges both layers: `env-level(base) + service(override)`. A service key overrides an env-level key with the same name.

Do not repeat a shared variable inside each service manifest. Repetition creates N copies (for example, 156 vars x 13 services = 2028 entries) and causes drift. Declare each shared variable once in `iac_config`. Ukar does not add a native "shared env set" inside `deploy_manifest`. That feature would duplicate `iac_config` and create two sources of truth.

## deploy-env-config-model-parameters

`iac_config-manage` manages the env-level layer (single source):
- Set `action="upsert"`, `env`, `name`, `value`, and `secret` (boolean).
- Provide governance fields `description`, `owner`, and `justification`. Missing fields return 422.
- The upsert registers real governance metadata and unlocks the gate in `deploy_manifest-add-env-var`.

`deploy_manifest-add-env-var` manages the service-specific layer:
- Pass `service`, `env`, and either `env_var` or `env_vars`.
- `env_var` accepts `{key, value?, secret?}` for a single entry (backward compatible).
- `env_vars` accepts `[{key, value?, secret?}, ...]` for an atomic bulk write. It takes precedence over `env_var`.
- Set `dry_run: true` to run only the governance gate with no write.
- Bulk writes are all-or-nothing. One empty key, duplicate key, or missing governance record rejects the full batch.

Use `X-Ukar-Workspace` to scope reads and writes. Run `deploy_manifest-parity` to check cross-env drift. Run `deploy_manifest-consumer-parity` to check owner collisions and cross-component drift (EP-117).

## deploy-env-config-model-example

```
# ENV-LEVEL LAYER (shared): declare once per key in iac_config, scoped by env
iac_config-manage action="upsert" env="qa" name="GCP_PROJECT" value="acme-api-qa" \
  description="GCP project for qa env" owner="acme-api" justification="base env config"
iac_config-manage action="upsert" env="qa" name="API_TOKEN" value="***" secret=true \
  description="common token for services" owner="acme-api" justification="shared secret"

# SERVICE-SPECIFIC LAYER (varies by service): declare in the service manifest
# Atomic bulk write: add 21 secrets for core-api in one call
deploy_manifest-add-env-var service="core-api" env="qa" env_vars=[
  {"key":"DB_PASSWORD","value":"***","secret":true},
  {"key":"STRIPE_KEY","value":"***","secret":true}
]
# Returns 200 {service:"core-api", env_vars:[...]} (all-or-nothing)

# dry_run: check governance for each key without writing
deploy_manifest-add-env-var service="core-api" env="qa" dry_run=true env_vars=[{"key":"DB_PASSWORD"}]
# Returns 200 {dry_run:true, ok:true, count:1}

# Single mode remains valid (backward compatible)
deploy_manifest-add-env-var service="core-api" env="qa" env_var={"key":"LOG_LEVEL","value":"debug"}

# Final merge = env-level(GCP_PROJECT, API_TOKEN) + service(DB_PASSWORD, ...); service override wins
```

## deploy-env-config-model-errors

- `deploy_manifest-add-env-var` returns 422 (`env var <KEY> has no governance record`) if `iac_config-manage action="upsert"` did not register the key first.
- The gate resolves the workspace from the request header `X-Ukar-Workspace`, not the boot workspace (CD-1240). Register governance in the same workspace that calls add.
- Bulk `env_vars` returns 400 with `env_vars[i].key is required` for an empty key.
- Bulk `env_vars` returns 400 with `duplicate key in batch: <KEY>` for a repeated key.
- On any bulk 400 or 422 error, the call writes nothing.
- `iac_config-manage` upsert without `description`, `owner`, or `justification` returns 422.

### Known limitations
- **Cross-workspace visibility (EP-117, open in CD-1252):** `iac_config` reads remain workspace-scoped. The orchestrator cannot see component `iac_config` keys. `iac_config-matrix` and `iac_config-parity` return only keys in the caller workspace. The governed read path (owner, consumers, and orchestrator) exists in the domain, but writes do not populate `owner_workspace_id` or `consumers`. Until CD-1252 closes, declare keys in the owner component workspace.
- **Generator merge (follow-up CD-1253):** `deploy_generate-manifest` does not read env-level `iac_config` yet. The client generator performs the merge today.

## deploy-env-config-model-antipatterns

- Do not repeat an env-level variable in every service manifest. That multiplies config (156 x 13) and creates drift. Declare it once in `iac_config`.
- Do not use bulk `env_vars` for variables shared across all services. Use bulk `env_vars` only for many service-specific keys on one service.
- Do not add a variable directly to the manifest before you register governance in `iac_config`. Always run `iac_config-manage action="upsert"` first, then `deploy_manifest-add-env-var`.
- Do not expect the orchestrator to read component `iac_config` keys before CD-1252 closes.
- Do not ask for a native "shared env set" inside `deploy_manifest`. `iac_config` is the single source for the env-level layer by design.
