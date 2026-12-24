title: "security surface attack paths — public entry to data with no auth step, in the ICG and in the call graph"
namespace: oracle
domain: tools
tags: [security, secsurf, attack-path, icg, domainmap, sec_role, cwe-306, call-coverage]
related_tools: [security.surface-check, ref.read, domainmap.analyze, deploy.manifest-save]
search_phrases:
  - "security surface check infra-attack-path code-attack-path verdict"
  - "why is the attack path check needs_evidence"
  - "how does the gate find a path from a public endpoint to a datastore"
  - "attack_path detector graph max_depth params"

## security-surface-attack-paths
The pack config/security-surface/attack-paths.yaml is always active. It has 2 critical checks with the detector kind `attack_path`. `security_surface-check` runs them.
`infra-attack-path` searches the ICG graph of each env: from a compute_workload or endpoint entity to a datastore entity, along any outgoing edge. An edge between two envs is not followed.
`code-attack-path` searches the domain map call graph: from an `http_handler` entity to a `db_access` entity. An `auth_middleware` entity on the path closes it.
The search is breadth first. It expands each node once and stops at `max_depth`. It reports the shortest open path to each sink.
A missing edge, role or fact is not proof of safety. It gives needs_evidence, never pass. Only needs_evidence and fail name an entry. A pass on the commit means the graph data exists and no entry reaches data. A workspace with no ICG entity or no analyzed scope gives needs_evidence on the commit.
The check reads stored data only: the ICG, the manifests and the domain map. It makes no live cloud read, so the report key stays deterministic.

## security-surface-attack-paths-parameters
`graph` is `infra` or `code`. `max_depth` is an integer from 1 to 32. A pack with another value does not load.
Infra exposure is the entity metadata key `ingress`. Only the exact values `all` (public) and `internal` are known. Every other value is unknown.
Infra auth is the manifest `auth_mode` of the entity: `iam` or `app` closes the path, `public` keeps it open, and empty is unknown.
The infra check fails only for ingress `all` with auth_mode `public`. Internal ingress or a declared auth mode gives pass. Every other case with a path gives needs_evidence.
The code check maps a handler to its scopes by its file path under the scope root. A scope with call gaps, no call edges or no measurement gives needs_evidence. A scope with no role tags gives needs_evidence on `scope:<key>`.

The repo file `.ukar/security-surface/edge-auth.yaml` (version 1) declares the auth functions that wrap the whole router. Each wrapper has `fqn`, `applied_in`, `covers`, `exclude_packages`, `exclude_handlers` and `reason`.
A wrapper is verified when `fqn` and `applied_in` are domain map entities and the call graph has the call `applied_in -> fqn`. A verified wrapper closes each handler in a `covers` package. A package match is on whole path segments. An exclude wins over covers.
An unverified wrapper gives needs_evidence on `edge-auth:<fqn>` and closes nothing. The PR gate reads the file from the target commit, so a PR cannot add its own exemption.

## security-surface-attack-paths-example

The lines below show the outcome of each case. The subject is env/type/name for infra and the handler FQN for code.
```text
infra fail:  dev/service/api  path (CWE-306): dev/service/api -> dev/service_account/sa -> dev/firestore_database/db; open: ingress all and auth_mode public
infra needs_evidence: dev/service/ingest  path (CWE-306): dev/service/ingest -> dev/bucket/reports; unknown: ingress "", auth_mode ""
code fail:   app.Open  path (CWE-306): app.Open -> app.repo -> app.SaveRow
code needs_evidence: web.Handler  not_evaluated: scope /r/web|typescript|fast: measured=true gaps=[dynamic] no_call_edges=false
```
A verified wrapper gives one pass outcome. It names the wrapper, the commit of the file, the count of covered handlers and the paths it closed.
```yaml
version: 1
wrappers:
  - fqn: ukar-core/internal/infra/httpapi.RequireToken
    applied_in: ukar-core/internal/app.NewServer
    covers: [ukar-core/internal/infra/httpapi, ukar-core/internal/infra/webui]
    exclude_handlers: [ukar-core/internal/infra/httpapi.HealthHandler]
    reason: RequireToken checks each request off loopback; only /health, /web/ and /ui/assets/ skip it.
```
Exclude each handler of a route that skips the auth. A test in internal/infra/secsurface pins the Ukar excludes to the open routes.
To close an infra needs_evidence, set `auth_mode` in the manifest with `deploy_manifest-save`, or record the ingress, then reconcile the ICG.

## security-surface-attack-paths-errors
A detector error gives a failed check with the error text. A baseline or a waiver cannot excuse it.
"relation dm_scope_role_coverage does not exist" or "relation dm_entity_roles does not exist": migration 0159 is not applied. The owner restarts ukar-core, then runs `domainmap_analyze` to tag the roles.
"entity X has two auth modes": two manifests derive the same ICG entity with different `auth_mode` values. Make them equal.
"the ICG entity, edge and auth readers are required" or "the code graph and call coverage readers are required": the ukar-core wiring is incomplete. The ukar-core log names the cause.

"edge auth at <commit>: ... unknown field" or "needs fqn, applied_in, reason and covers": the edge auth file is not valid. The code check fails until the file is fixed.
"wrapper X is not in the domain map" or "the call graph has no call A -> B": the wrapper is not verified. Run domainmap analyze, or fix the names in the file.

## security-surface-attack-paths-antipatterns
Do not read needs_evidence as safe. It means that the data cannot prove the path closed.
Do not add an edge or a role by hand to close a path. Fix the code or the manifest, then analyze or reconcile again.
Do not expect the code check to see a middleware that wraps a handler from outside. Only an auth_middleware on the call path from the handler closes it.
Do not put a handler in `covers` when its route skips the wrapper. List each such handler in `exclude_handlers`. The verification reads the live domain map, not the commit.
Do not expect a code-to-infra join. The canonical resource key does not connect the two graphs yet.
