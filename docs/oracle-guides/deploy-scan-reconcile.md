---
title: "deploy-scan-reconcile - live config scan, drift detection, and pre-deploy checks (EP-115)"
domain: tools
tags: [deploy, scan, reverse-engineer, reconcile, preflight, infra-verify, parity, drift, cmdb, icg, gcp, cloudrun, ukar-infra, ep-115]
related_tools: [deploy_reverse-engineer, deploy_reconcile, deploy_reconcile-graph, deploy_preflight, deploy_infra-verify, deploy_manifest-parity, deploy_manifest-consumer-parity, deploy_log-assess]
search_phrases:
  - which Ukar tool to use for deploy scanning
  - how to scan live service config and infer gaps against the manifest (reverse-engineer)
  - how to detect drift between desired manifest and live GCP state
  - how to reconcile a manifest with live infrastructure (deploy reconcile)
  - how to run pre-deploy checks without applying changes (preflight secrets quota network gate)
  - how to check if infrastructure resources exist and are healthy (infra-verify)
  - how to check env-var parity across environments for a service (manifest-parity)
  - how to merge observed Cloud Run state into the ICG graph (reconcile-graph)
  - how to scan deploy logs for ERROR FATAL WARN (log-assess)
  - missing vpc_connector unreachable private service env-key drift Cloud Run
  - deploy reverse-engineer 500 internal error gcloud user auth reauth
  - how to find a service whose live Cloud Run service account is not the account of the manifest
  - reverse-engineer uses gcloud auth login user credentials not ADC application-default
  - reverse-engineer found=false for all services runtime_name runtime_prefix runtime_name_overrides Cloud Run
  - states read job-exists-not-read not-found read-error reverse-engineer reconcile-graph reasons skipped
---

## deploy-scan-reconcile

These read-only tools (EP-115) scan live configuration, detect drift, and run pre-deploy checks. Run them before any deploy change. None mutates infrastructure.

### Tool overview
- `deploy_reverse-engineer` reads the live Cloud Run revision for every service declared in the env manifests. It audits live state against each manifest to report gaps such as missing `vpc_connector` or env-key drift.
- `deploy_reconcile` compares one manifest against live infra and fails fast when the provider is unavailable.
- `deploy_reconcile-graph` writes observed fields (`vpc_connector`, `vpc_egress`, probes, `live_env_keys`, `observed=true`, `observed_service_account`) to the ICG `service` entity metadata. It reads all services before its first write. A `read-error` leaves the graph unchanged. It is idempotent and touches no manifest or infra.
- `deploy_preflight` runs manifest validation, blocking gates, `config-value-source` (EP-115 W5), and `manifest-parity` without applying changes.
- `deploy_infra-verify` runs validate and audit for one service.
- `deploy_manifest-parity` reports cross-env env-var key drift.
- `deploy_manifest-consumer-parity` (EP-117) reports owner collisions and cross-component drift.
- `deploy_log-assess` scans log lines for `ERROR`, `FATAL`, and `WARN`.

These tools complement `ibom_*` (structured inventory) and `deploy-manifest-core` (manifest CRUD).

### Runtime name resolution
`deploy_reverse-engineer`, `deploy_runbook-compile`, and `deploy_preflight` resolve the Cloud Run runtime name with one rule:
1. Manifest `runtime_name` wins if set.
2. Otherwise use the orchestrator workspace `runtime_name_overrides` env (`logical=physical,logical2=physical2`).
3. Otherwise prepend the orchestrator `runtime_prefix` to the logical service name.
4. Otherwise use the logical name.

Example (acme-api): `core-api` maps to `acme-api-backend` via override. `email-sender-go` maps to `acme-api-email-sender-go` via prefix.

### Live states and auth
Each service ends in one `live.state`:
- `read`: found a Cloud Run Service and read its config. Only this state sets `live.found=true`.
- `job-exists-not-read`: found no Service, but a Cloud Run Job shares the runtime name. The tool does not read Job config.
- `not-found`: found neither Service nor Job.
- `read-error`: gcloud failed for another reason on the Service or Job check. The tool stops with 422 and names the service, runtime name, and gcloud message.

`live.runtime_name` reports the queried name. Auth uses gcloud user credentials (`gcloud auth login`), not ADC. `gcloud run services describe` ignores Application Default Credentials.

`deploy_reconcile-graph` updates the graph only for state `read`. Other states go to `skipped` with entries in `reasons`. A `read` service with no graph entity also appears in `reasons`.

### Env key and service account audits
The audit reads manifest env keys from `Manifest.EnvVars` in Postgres, not repo YAML. `use_groups`, `params`, `flags`, and `services` add no env keys because the renderer emits only `EnvVars`. Any live env key absent from `EnvVars` is real manifest drift.

The audit also compares service accounts. It reads the service template account against `ServiceAccounts` in the manifest. Any live account absent from `ServiceAccounts` creates a gap and sets `ok=false`. A live revision that names no account runs as the default compute account. Declaring a dedicated account while the live revision uses the default account creates a gap. Declaring the default compute account matches it. When the manifest declares no account, the audit adds a note and no gap. It reads only the template, not traffic-split revisions. `deploy_reconcile-graph` stores the live account in `observed_service_account`. An empty string means the default account.

## deploy-scan-reconcile-parameters

- `deploy_reverse-engineer`: requires `project`, `region`, and `env` (user auth via `gcloud auth login`, not ADC). Accepts optional `service` (logical name) to return full detail for one service; unknown names return 404.
- `deploy_reconcile-graph`: requires `project`, `region`, and `env` (same user auth).
- `deploy_reconcile`: requires `service` and `env`.
- `deploy_preflight`: requires `workspace_id`. Optional `service` and `env` trigger manifest validation. Optional `pipeline_id` triggers gate checks.
- `deploy_infra-verify`: requires `service` and `env`.
- `deploy_manifest-parity`: takes no parameters and scans all services and envs.
- `deploy_manifest-consumer-parity`: takes no parameters.
- `deploy_log-assess`: requires `lines` (string array).

Pass header `X-Ukar-Workspace` to scope requests. The runtime name is not a parameter. It comes from manifest `runtime_name` and the workspace `runtime_prefix` and `runtime_name_overrides` env vars (component resolves to orchestrator).

Both `deploy_reverse-engineer` and `deploy_reconcile-graph` accept `format`:
- Default `full` returns full output.
- `brief` for `deploy_reverse-engineer` returns counts per state, `drift_items`, and one line per service with state, `runtime_name`, `gaps`, `notes` count, and reason. Empty `notes` lists omit `notes`.
- `brief` for `deploy_reconcile-graph` returns `updated` and `skipped` lists with each skip reason.

## deploy-scan-reconcile-example

```
# Scan live config vs. manifest (requires gcloud auth login, not ADC)
deploy_reverse-engineer project="acme-api-dev" region="us-central1" env="dev"
# Returns: services:[{service:"core-api", live:{found, state, runtime_name:"acme-api-backend"}, gaps:[...]}]
# live.state = read | job-exists-not-read | not-found; read-error stops with 422
# 422 with "Reauthentication failed. cannot prompt during non-interactive execution"
#   -> ukar-core runs under launchd (non-interactive); see errors section

# Account gap: manifest declares api-sa, live revision uses default account
# Returns: gaps:["service account declared in the manifest (api-sa@...) but the live revision names none, so it runs as the default account"], ok:false
# No account in manifest -> notes:["the manifest declares no service account, so the audit made no check; ..."], ok stays true

# Drift for one service (desired manifest vs. live infra)
deploy_reconcile service="acme-web" env="dev"

# Pre-deploy checks without applying
deploy_preflight workspace_id="UKAR" service="acme-web" env="staging"
# Returns: {ok:false, checks:[{name:"config-value-source", status:"fail", detail:"VPC_CONNECTOR ..."}]}

# Check whether infra exists and reports healthy status
deploy_infra-verify service="acme-web" env="dev"
# Returns: {ok, checks:[...]}

# Env-var parity across envs and components
deploy_manifest-parity            # cross-env
deploy_manifest-consumer-parity   # cross-component (EP-117)

# Record observed state in ICG graph (idempotent, mutates no infra)
deploy_reconcile-graph project="acme-api-dev" region="us-central1" env="dev"
# Returns: {env, updated, skipped, reasons:{"<service>":"<reason>"}}
```

## deploy-scan-reconcile-errors

- Invalid gcloud auth in `deploy_reverse-engineer` or `deploy_reconcile-graph` returns 422 with the real gcloud error (CD-1187 via `deploy.ErrProviderReadFailed`). Auth requires `gcloud auth login`, not ADC.
- `Reauthentication failed. cannot prompt during non-interactive execution`: `ukar-core` runs non-interactively under launchd and hits org reauth policy. Run `gcloud auth login` interactively with the same `$HOME` and `CLOUDSDK_CONFIG` to refresh the token (~1 hour). Use a service account as the durable fix (follow-up).
- `not-found` and `job-exists-not-read` return HTTP 200 as findings, not errors. Only exact gcloud messages `Cannot find service [<name>]` or `Cannot find job [<name>]` classify as `not-found`. Any other message classifies as `read-error`.
- `read-error` (`PERMISSION_DENIED`, quota, reauth, wrong project) returns 422 with `depapp: read live <service> (runtime name <name>): ... (<gcloud message>)`.
- An invalid Cloud Run runtime name (`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`) returns 422 before calling gcloud. The message names the source (manifest `runtime_name`, override, prefix, or logical name).
- A failure reading the scope workspace for prefix or overrides returns 422 instead of falling back to the logical name.
- If most services return `not-found`, check `live.runtime_name`. If it equals the logical name, set `runtime_prefix` or `runtime_name_overrides` in the orchestrator workspace.
- `deploy_reconcile` fails fast when the provider is unavailable.
- `deploy_preflight` without `workspace_id` returns 400. A failed check returns HTTP 200 with `{ok:false}`. Inspect each `check.status` and `detail`.
- `deploy_manifest-parity` returns `ok=false` when an env key exists in some envs and not others.
- `deploy_infra-verify` without a saved manifest returns 404.
- Project context: Azure CI/CD is unavailable. Validation runs locally; a green preflight does not mean a remote gate passed.

## deploy-scan-reconcile-antipatterns

- Do not deploy without `deploy_preflight` first. Config errors in production are expensive to reverse.
- Do not hand-type values derivable from infra. On `config-value-source` failure, pull the value from the ICG graph.
- Do not confuse `deploy_reconcile` (read-only drift report) with `deploy_reconcile-graph` (writes observed state to CMDB). Neither mutates infra.
- Do not ignore a missing `vpc_connector` gap. Private services become unreachable at runtime.
- Do not read `live.found=false` as "service does not exist" before checking `live.state` and `live.runtime_name`.
- Do not respond to mass `not-found` results by creating manifests or services. Check `runtime_prefix`, `runtime_name_overrides`, and `runtime_name` first.
- Do not treat `job-exists-not-read` as a failure. It indicates a Cloud Run Job whose config these tools do not read.
- Do not assume auth uses ADC. These tools require `gcloud auth login` user credentials.
- Do not diagnose 500 errors from the masked `"internal error"` body (CWE-209). Check `/tmp/ukar-core.log` for slog details.
- Do not read a service account note as a pass. The audit made no check because the manifest declares no account.
- Do not ignore a default-account gap. The live revision runs as the default account instead of the declared account.
- Do not use this audit to inspect traffic splits. It reads only the service template.
