---
title: "deploy-manifest-param-ref - third manifest config category for runtime-mutable resources (Parameter Manager)"
domain: tools
tags: [deploy, deploy_manifest, param-ref, parameter-manager, runtime-config, ep-117, solid]
related_tools: [deploy_manifest-add-param, deploy_manifest-remove-param, deploy_manifest-add-env-var, iac_config-manage, iac_param-seed, deploy_manifest-parity]
search_phrases:
  - where to declare a variable that changes without redeploy
  - where to configure rpm ttl llm max tokens and llm model name
  - gcp parameter manager in deploy manifest
  - runtime config that is neither an env var nor a secret
  - service dependency on a versioned parameter
  - config rollback without a new deploy
  - why ParamRef is not an EnvVar or ConfigKey
  - how to use deploy_manifest-add-param
  - value divergence across environments is not drift for params
  - ParamRef key and reference fields
---

## deploy-manifest-param-ref

`ParamRef` is the third config category in `deploy_manifest` (EP-117/CD-DEPLOY-MANIFEST-PARAM-REF). The first two are `EnvVar{secret:false}` (literal) and `EnvVar{secret:true}` (secret). Deploy injects both `EnvVar` types as env vars.

`ParamRef` declares a service dependency on an externally versioned resource, such as a GCP Parameter Manager parameter. The app reads it directly through the API at runtime. Deploy never injects it as an env var.

`ParamRef` stores no value. It stores only `key` (logical name) and `reference` (resource name or path). Users update values directly in Parameter Manager without redeploy and roll back by version. Typical examples include RPM, TTL, `llm_max_tokens`, and `llm_model_name`.

By design (SOLID/LSP), `ParamRef` is not a variant of `EnvVar` or `ConfigKey`. `deploy_manifest-parity`, `CheckKeyParity`, and `CheckOwnershipParity` inspect only `env_vars`. Differences in `params` across environments or over time represent normal behavior, never drift.

## deploy-manifest-param-ref-parameters

- `deploy_manifest-add-param`: requires `service`, `env`, `key`, and `reference`. Optional `dry_run` runs only the governance gate without writing. It requires a prior EP-117 governance record via `iac_config-manage action="upsert"` for `key`. Without that record, it returns 422.
- `deploy_manifest-remove-param`: requires `service`, `env`, and `key`. It deletes the entry matching `key`.

Both tools write to the additive field `Manifest.Params []ParamRef`. `NewManifest` omits this field. Mutations preserve `Params` explicitly, like `WorkloadType` and `Ownership`. Responses return the snake_case manifest DTO with `params:[{key,reference}]`.

## deploy-manifest-param-ref-example

```
# Register governance for the key (same flow as env vars and secrets)
iac_config-manage action="upsert" env="prod" name="llm_model_name" \
  description="active LLM model" owner="acme-api" justification="dynamic config without redeploy"

# Declare the dependency in the service manifest
deploy_manifest-add-param service="core-api" env="prod" \
  key="llm_model_name" reference="projects/p/locations/global/parameters/llm-model-name"
# Returns 200 {service:"core-api", params:[{key:"llm_model_name", reference:"projects/p/locations/global/parameters/llm-model-name"}]}

# dry_run: check only the governance gate without writing
deploy_manifest-add-param service="core-api" env="prod" key="rpm" reference="..." dry_run=true
# Returns 200 {dry_run:true, ok:true}

# Delete the dependency
deploy_manifest-remove-param service="core-api" env="prod" key="llm_model_name"
```

## deploy-manifest-param-ref-errors

- `deploy_manifest-add-param` without prior `iac_config-manage action="upsert"` returns 422 (`param <KEY> has no governance record`).
- Empty `service`, `key`, or `reference` returns 400.
- When validation or the governance gate fails, the tool writes nothing.
- `deploy_manifest-remove-param` with a missing `key` is idempotent and returns no error.

## deploy-manifest-param-ref-antipatterns

- Do not treat `ParamRef` as an `EnvVar` or `ConfigKey`. Do not expect `deploy_manifest-parity` or `deploy_manifest-consumer-parity` to flag `params` differences across envs.
- Do not store a parameter value in `ParamRef`. Put only the resource name or path in `reference`.
- Do not confuse `ParamRef` with `iac_param-seed`. `iac_param-seed` creates and seeds the Parameter Manager resource (create-only, per env). `ParamRef` only declares a service dependency on that resource.
- Do not ask deploy to resolve or pin a parameter version. Manage active versions and rollbacks outside the deploy pipeline.
