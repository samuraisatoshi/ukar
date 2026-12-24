---
title: "deployment-runbook - compile and run the deterministic deploy runbook (deploy.runbook-compile)"
domain: tools
tags: [deploy, runbook, runbook-compile, deployment, greenfield, brownfield, idempotent, gcloud, cloud-run]
related_tools: [deploy_runbook-compile]
search_phrases:
  - how to compile a deployment runbook from a manifest using deploy.runbook-compile
  - how to run deterministic deployments without agent-written scripts EP-DEPLOYMENT-RUNBOOKS
  - how greenfield and brownfield share one idempotent runbook
  - how the physical service name resolves from runtime_prefix and runtime_name
  - how to run a compiled deployment runbook with ukar-cli runbook run
  - why recompiling an unchanged manifest is a no-op
  - what are the canonical phases of a deployment runbook
  - runbook compile deployment manifest deterministic gcloud cloud-run idempotent dry-run
---

## deployment-runbook

`deploy.runbook-compile` (`ukar-infra`; MCP `mcp__ukar-infra__deploy_runbook-compile`) compiles the Ukar manifest for `(service, env)` into a `deployment` runbook. Compilation is deterministic and uses zero LLM calls. The same input always produces the same runbook.

The runbook ID is fixed as `deploy-<service>-<env>`. The runbook engine persists it as a versioned upsert. Recompiling an unchanged manifest is a no-op, and the version stays unchanged.

The runbook runs these canonical phases in order:

1. `preflight`: built-in gate that aborts if `deploy.preflight` returns `ok=false`.
2. `apis`: enables the union of required APIs.
3. `shared-infra`: platform-owned resources, in composed scope only.
4. `params-seed`: create-only invariant; never updates existing defaults.
5. `sa-iam`: configures service accounts and IAM bindings.
6. `secrets-check`: checks secret existence only, never secret values.
7. `infra-deps`: applies consumer bindings.
8. `build-push`: confirms the container image exists in the registry.
9. `deploy`: runs `gcloud run deploy` with all manifest flags. Uses `--set-env-vars` with delimiter `^@^` so values keep commas. Passes secrets only by reference with `--set-secrets=K=name:ver`.
10. `verify`: checks `Ready=True`.

Greenfield and brownfield environments use the same runbook. Each step is idempotent (`describe || create`, plus update).

The compiler resolves the physical service name in this priority order:
1. `Manifest.RuntimeName` (direct override)
2. Workspace `runtime_name_overrides`
3. `runtime_prefix` + `service` (for example, `acme-api` uses prefix `acme-api-` and override `core-api=acme-api-backend`)

All steps use `target:local`. A human executes the runbook with `ukar-cli runbook run deploy-<service>-<env> --param project=<id> --param region=<region>`. The runner resolves `{{project}}` and `{{region}}` at runtime.

## deployment-runbook-parameters

`deploy.runbook-compile` accepts these inputs:
- `service` (required): target service name.
- `env` (required): target environment name.
- `dry_run` (optional boolean): when `true`, returns the rendered phases without saving.

The server scopes calls via `X-Ukar-Workspace`. Scope flows from component to orchestrator. `CanRead` (`EP-117`) filters reads.

The scoped workspace requires these prerequisites:
- A registered manifest with a non-empty `image`.
- `runtime_prefix` or `runtime_name_overrides` set in workspace envs (`workspace.set-env`).
- A cloud project for the target env (`workspace.cloud-project-add`). A missing cloud project causes a fatal error.

The response returns `{runbook_id, runtime_name, version, registered, dry_run, phases[]}`. `registered` is `false` on a dry run or a no-op.

## deployment-runbook-example

```text
# dry-run (inspect without saving)
ukar-cli tool deploy.runbook-compile --json '{"service":"core-api","env":"dev","dry_run":true}'

# compile and save (an agent can run this because it only writes data)
ukar-cli tool deploy.runbook-compile --json '{"service":"core-api","env":"dev"}'
# -> {runbook_id:"deploy-core-api-dev", runtime_name:"acme-api-backend", registered:true, version:N}

# recompile without manifest changes -> no-op (registered:false, same version)

# run (human operator, using gcloud credentials)
ukar-cli runbook run deploy-core-api-dev --param project=acme-api-dev --param region=us-central1
ukar-cli runbook run deploy-core-api-dev --dry-run   # show resolved steps
```

## deployment-runbook-errors

- Missing manifest: returns `422` (`"register the manifest before compiling"`).
- Empty `image` on `cloud-run`: returns `422` (`"materialize the baseline (reverse-engineer) or set the image"`).
- Missing cloud project for `env`: returns `422` pointing to `workspace.cloud-project-add`.
- Workload `static-site` or `go-binary`: returns `422` (`ErrUnsupportedWorkload`, reserved for future epic cards).
- Plaintext credential in a step (JWT, PEM, `AIza`, `sk-`, `ya29`, or opaque literal after `password|token|secret`): compiler rejects the runbook with `ErrCompiledRunbookInvalid`. Pass secrets only by reference.

## deployment-runbook-antipatterns

- Do not edit a `deployment` runbook manually. Change the manifest and recompile. Manual edits disappear on the next compilation.
- Do not hardcode `project` or `region` in a step. Pass `{{project}}` and `{{region}}` through `--param` at runtime.
- Do not put secret values in a manifest or runbook. Use `name:version` references. Runtime values live in Secret Manager. Human source values live in the `pass+gpg` vault and enter via stdin pipe.
- Do not let an agent execute staging or production deploys. A human operator runs `ukar-cli` under org guardrails.
- Do not edit out step-0 `preflight`. Skip a gate only through `deploy.gate-skip` with an audited justification.
