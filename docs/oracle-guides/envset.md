---
title: "envset - Manage environment variable sets in Ukar"
domain: tools
tags: [envset, environment, variables, baseline, snapshot, merge, credential, ukar-code]
related_tools: [envset-baseline, envset-create, envset-delete, envset-get, envset-list, envset-merge, envset-snapshot, envset-status]
search_phrases:
  - how to create an environment variable set in Ukar
  - how to save an env var baseline in Ukar
  - how to list workspace envsets in Ukar
  - how to merge two envsets in Ukar
  - envset create delete get list merge snapshot baseline status
  - how to manage environment configurations by context in Ukar
---

## envset

The `envset-*` tools in `ukar-code` manage named sets of environment variables.
Use them to organize variables by context (dev, staging, prd, service, or domain) and track changes.
- `envset-baseline` saves the current state as a named reference.
- `envset-create` creates a new named envset.
- `envset-delete` deletes an envset.
- `envset-get` reads the values of an envset.
- `envset-list` lists all envsets in the workspace.
- `envset-merge` combines two envsets with conflict handling.
- `envset-snapshot` captures the active state at the current time.
- `envset-status` returns status and metadata for workspace envsets.

## envset-parameters

- `envset-baseline`: Requires `workspaceId` and `label`. Saves the active environment as a named baseline.
- `envset-create`: Requires `workspaceId`, `name`, and `vars` (key-value object). Accepts optional `description`. Returns `{envset_id, name}`.
- `envset-delete`: Requires `workspaceId`, `name`, and boolean `confirm`.
- `envset-get`: Requires `workspaceId` and `name`. Returns `{name, vars: {key: "[MASKED]"|value}, created_at, updated_at}`. The tool masks sensitive values.
- `envset-list`: Requires `workspaceId`. Returns `{envsets: [{name, var_count, updated_at}]}`.
- `envset-merge`: Requires `workspaceId`, `source`, and `target` names. Accepts optional `conflict_strategy` (`"source-wins"`, `"target-wins"`, or `"error"`, default `"error"`). Returns the merged envset.
- `envset-snapshot`: Requires `workspaceId`. Accepts optional string `label`.
- `envset-status`: Requires `workspaceId`. Returns `{active_envset, var_count, last_modified, baselines: [...]}`.

## envset-example

```
# Create an envset for the staging environment
envset-create workspaceId="UKAR" name="staging" vars={"DATABASE_HOST":"pg-staging.internal","LOG_LEVEL":"debug"} description="Variables for staging environment"

# List workspace envsets
envset-list workspaceId="UKAR"
# Returns: {envsets:[{name:"staging", var_count:12, updated_at:"..."}, {name:"prd", var_count:15, updated_at:"..."}]}

# Save a baseline before making changes
envset-baseline workspaceId="UKAR" label="pre-ep111-deploy"

# Check the current status
envset-status workspaceId="UKAR"
# Returns: {active_envset:"staging", var_count:12, baselines:["pre-ep111-deploy", ...]}
```

## envset-errors

- `envset-create` with a duplicate `name` returns 409 `"envset already exists"`.
- `envset-delete` without `confirm: true` returns 422 `"confirm required"`.
- `envset-get` for a missing envset returns 404.
- `envset-merge` with `conflict_strategy: "error"` and conflicting variables returns 409 `"merge conflict"` plus the conflicting keys.
- `envset-snapshot` without `label` succeeds and generates an automatic timestamp label.

## envset-antipatterns

- Never store API keys or secrets in plain text inside `envset-create vars`. Use `workspace_set-env` with process env vars or `credential_*`.
- Do not use `envset-get` to inject secrets into prompts. It masks sensitive values.
- Do not create one envset per card. Create one per execution context (dev, staging, prd, or service).
- Always run `envset-baseline` before `envset-merge` or destructive changes. A merge with `"source-wins"` overwrites values silently.
- Run `envset-status` before deploys or tests to confirm which envset is active.
