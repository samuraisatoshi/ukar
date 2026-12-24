---
title: "domainmap-multi-root - register multiple domain roots and batch analyze (analyze-all)"
domain: tools
tags: [domainmap, multi-root, scope-key, analyze-all, analyze-all-async, roots-add, monorepo, ukar-code]
related_tools: [domainmap_analyze, domainmap_analyze-all, domainmap_analyze-all-async, domainmap_analyze-all-status, domainmap_roots-add, domainmap_roots-list, domainmap_roots-remove, domainmap_implementors]
search_phrases:
  - how to register multiple domain roots in a monorepo in Ukar
  - how to analyze all roots and languages in one call
  - domainmap analyze-all roots-add scope-key multi-root
  - analyze-all timeout fetch failed large workspace async job
  - how to analyze all roots in the background without blocking analyze-all-async status poll
  - why two analyze calls on different roots overwrote each other
  - root_name vs raw root path in domainmap analyze
  - domainmap implementors ErrTypeCheckRequired syntax and type_check coexisting
  - why implementors failed with type-check extraction required
  - kotlin one root per project or per Gradle module cross-module callers empty dependents
---

## domainmap-multi-root

A single `Workspace.Directory` field cannot represent a monorepo with multiple language folders such as `backend-go/`, `frontend-ts/`, and `mobile-kotlin/`.
EP-DOMAINMAP-MULTI-ROOT solves this with an additive scope model.
Each `(root, language, mode)` combination forms its own layer with a `scope_key`:
`ComputeScopeKey(root, language, mode) = clean(root)+"|"+language+"|"+mode`.

Analyzing a second root never deletes entities from the first root.
Each `dm_scope_state` row stores an independent `(workspace_id, scope_key)` entry.
Stale file pruning compares the file list only against the same `scope_key`.
Before this fix, analyzing `root=A` and then `root=B` silently deleted all entities from `A`.

A registered `DomainRoot` (`domainmap_roots-add`) stores:
- `name`: Stable identifier.
- `path`: Current folder path (can change when you reorganize the repo).
- `language`: Optional hint that acts as part of the root identity.

Both `domainmap_analyze root_name=X` and `domainmap_analyze-all` compute the same `scope_key` for the same registered root.

## domainmap-multi-root-parameters

- `domainmap_roots-add`:
  - `workspace_id` (required).
  - `name` (required): Charset `[A-Za-z0-9._-]`, max 128 bytes, no `..`. Invalid names return `ErrInvalidRootName`.
  - `path` (required): Must exist on disk inside server `analyzeBase` (or `Workspace.Directory` as fallback).
    Invalid or out-of-base paths return HTTP 400 `"path must be an existing, in-base directory"` (CD-DOMAINMAP-ROOTS-HARDENING).
  - `language` (optional).
  - Upserts by `(workspace_id, name)`. Re-registering the same `name` updates `path` and `language`.
  - Returns `{name, path, language}` with the canonical absolute `path` (symlinks resolved), even when input uses relative paths or `..`.
- `domainmap_roots-list`:
  - `workspace_id` (required).
  - Returns `{roots: [{name, path, language}]}`. An empty list is not an error.
- `domainmap_roots-remove`:
  - `workspace_id` and `name` (required).
  - Returns HTTP 404 `domainmap: not found` if `name` does not exist.
- `domainmap_analyze`:
  - Accepts `root_name` as an alternative to `root`. The server ignores `root_name` when you pass `root`.
  - Resolves `path` from the registered `DomainRoot` and inherits `language` when omitted.
  - Raw `root=` and the default fallback also look up the registry by path. All three paths converge on the same `scope_key`.
- `domainmap_analyze-all`:
  - `workspace_id` (required).
  - `modes` (optional): Array of `"syntax"` or `"type_check"` (default `["syntax"]`). Unknown values return HTTP 400 `invalid mode: X`.
  - Iterates every registered `DomainRoot` times each mode, deduplicated by `(path, language, mode)`.
  - Without registered roots, it falls back to `Workspace.Directory` (one row per mode, `name:"<workspace-directory>"`).
  - Returns `{results: [{name, path, language, mode, entity_count, relation_count, status, error}]}`. `status` is `"ok"` or `"error"` per row.

## domainmap-multi-root-example

```
# Register 3 roots of a monorepo
domainmap_roots-add workspace_id="acme-api" name="backend-go" path="/repo/backend" language="go"
domainmap_roots-add workspace_id="acme-api" name="frontend-ts" path="/repo/frontend" language="typescript"
domainmap_roots-add workspace_id="acme-api" name="mobile-kotlin" path="/repo/mobile" language="kotlin"

# Analyze all roots in both modes
domainmap_analyze-all workspace_id="acme-api" modes=["syntax","type_check"]
# Returns: {results: [
#   {name:"backend-go", path:"/repo/backend", language:"go", mode:"syntax", entity_count:340, status:"ok"},
#   {name:"backend-go", path:"/repo/backend", language:"go", mode:"type_check", entity_count:340, status:"ok"},
#   {name:"frontend-ts", ..., mode:"syntax", status:"ok"},
#   {name:"mobile-kotlin", ..., status:"error", error:"invalid or out-of-base root: /repo/mobile"}
# ]}
# One failure (for example, a deleted or moved folder) does not stop the other rows.
# roots-add already rejects paths outside analyzeBase or Workspace.Directory with HTTP 400.

# Re-analyze one root by name using the same scope_key as analyze-all
domainmap_analyze workspace_id="acme-api" root_name="backend-go" mode="type_check"
```

## domainmap-multi-root-errors

- Invalid `name` on `domainmap_roots-add` (empty, `/`, `\`, `..`, or >128 bytes):
  HTTP 400 `"domainmap: domain root name must match [A-Za-z0-9._-], be at most 128 bytes, and not contain '..'"`.
- Missing or out-of-base `path` on `domainmap_roots-add`:
  HTTP 400 `"path must be an existing, in-base directory"`. Validation runs at registration time (CD-DOMAINMAP-ROOTS-HARDENING).
- Unknown `root_name` on `domainmap_analyze`: HTTP 404 `domainmap: not found`.
- Invalid value in `modes` on `domainmap_analyze-all`: HTTP 400 `invalid mode: bogus`. Rejection happens before any root runs.
- `domainmap_analyze-all` with no registered `DomainRoot` and no `Workspace.Directory`: HTTP 400 prompting registration via `roots-add`.
- A root that disappears or leaves `analyzeBase` after registration does not abort the batch.
  It produces `status:"error"` on that row because `confineRoot` runs again per target during analysis.

## domainmap-multi-root-antipatterns

- Never expect a second root analysis to overwrite or delete the first root. Each `(root, language, mode)` is an independent additive layer.
  - To delete layers and entities of a deleted root, use `domainmap_prune-orphan-scopes`. Preview first, then pass `apply=true`.
  - To rebuild a registered root, use scoped `domainmap_reset` with `root` or `root_name` (preview first).
  - Full `domainmap_reset` without a selector deletes the whole workspace.
  - All three deletion paths purge ghost vectors in the same call. Run `domainmap_purge-ghost-vectors` to run that step alone.
- Do not confuse `root_name` (stable across folder moves) with the raw registered `path` (current pointer value).
- Do not register two `DomainRoot` entries for the same physical `path`.
  `domainmap_analyze-all` deduplicates by `(path, language, mode)`, but `roots-list` still shows both names.
- Do not call `domainmap_analyze` without `root` or `root_name` to cover multiple roots.
  It analyzes only `Workspace.Directory`. Use `domainmap_analyze-all` for all registered roots.
- `domainmap_implementors` does not require `mode="type_check"` on every workspace scope.
  Gating works per edge: an `implements` edge is verified when `Metadata[verified_by]="typecheck"` (from `go/types.Implements()`).
  Therefore, `syntax` and `type_check` roots coexist in the same workspace.
  `ErrTypeCheckRequired` applies only to the queried interface when it has no verified edge yet.
  Re-analyze only the root with that interface and its implementations using `mode="type_check"`. Do not run a full reset.

### Kotlin root scope

For Kotlin, do not register one root per Gradle module.
Register one root for the whole project (for example, `android/` with all modules).
The extractor resolves calls, supertypes, and imports only against declarations in the same root.
With one root per module, cross-module calls stay unresolved (`recv.method`, confidence 0.5) and miss the caller file path.
`domainmap_roots-add` rejects a root that contains or sits inside another registered root.
Delete per-module roots with `domainmap_roots-remove`. Prune their layers with `domainmap_prune-orphan-scopes`. Then register the single root.
If `prune-orphan-scopes` marks layers as blocked because the workspace directory sits on another branch, run `domainmap_reset` and then `domainmap_analyze-all`.
The extractor reads only explicitly declared types (properties, parameters, constructors, typed locals, or constructor-initialized locals).
Inferred types, call chains, and extension functions stay unresolved.
The extractor never guesses between two identical names in the same package inside the root.
Overloads share one entity per class and member name.
The `ukar-core` log prints one `kotlin call resolution` line per root with `resolved`, `external`, and `unresolved` counts.

### Java root scope

For Java, register one root over the Maven or Gradle project and use `language="java"` (CD-DOMAINMAP-JAVA).
The extractor reads packages, classes, interfaces, enums, records, methods, and constructors.
It outputs imports, extends (`embeds`), implements, and method-to-type `references` edges.
Type names resolve from file types, imports, `java.lang`, and the current package. It does not read a classpath.
It skips `target` beside `pom.xml` and `build` beside a Gradle build file. It keeps source packages with those names.
The cgo build reads calls on `this`, on the own type, and on a type name. It does not map calls on a variable.
The non-cgo release uses a regex extractor that yields the same entities and structural edges, without `calls` edges.

An unknown language returns HTTP 422 and lists the supported languages.
Without a language, every extractor runs in name order and merges into one union.
An extractor error fails the whole run, names the language, and writes no partial map.

## domainmap-analyze-all-async

`domainmap_analyze-all-async` is the asynchronous counterpart of `analyze-all` (CD-DOMAINMAP-ANALYZE-ALL-ASYNC).
Large multi-root workspaces can exceed 120 seconds synchronously and fail with `"network error connecting to ukar-core: fetch failed"`.
`domainmap_analyze-all-async {workspace_id}` returns `{workspace_id, job_id, status:"started"}` immediately.
It runs the batch in a sequential goroutine per workspace using the shared `resolveAnalyzeAllTargets` helper.
Resubmitting while a job runs returns the same `job_id` with `status:"running"` and avoids duplicate work.
Poll `domainmap_analyze-all-status {workspace_id, job_id}` for `{job_id, status: running|done|error, results:[...], started_at, finished_at}`.
`results` grows as each root finishes.
The synchronous `analyze-all` endpoint remains for compatibility, but large workspaces should use the async pair.
In a large multi-root workspace (for example a `web-app` root with thousands of entities), submit returns immediately and the batch runs asynchronously.

## domainmap-analyze-all-async-parameters

- `domainmap_analyze-all-async`:
  - `workspace_id` (required in body; `X-Ukar-Workspace` header does not replace it).
  - `modes` (optional): Array, default `["syntax"]`. Same values as synchronous `analyze-all`.
  - Returns HTTP 202 `{workspace_id, job_id, status}`. `job_id` is never empty.
  - `status` is `started` for a new job, or `running` for an idempotent resubmit (even when the cap is full).
  - When the global cap (1 batch across all workspaces) is full, a new job gets HTTP 429 with `Retry-After: 30`.
  - The 429 body contains `{error, workspace_id, retry_after_seconds}` and no `job_id`.
- `domainmap_analyze-all-status`:
  - `workspace_id` or `job_id` (at least one; `job_id` takes precedence).
  - Returns `{job_id, workspace_id, status, results[], started_at, finished_at?}`.

## domainmap-analyze-all-async-example

```
# Large workspace: synchronous call times out - use the async pair
domainmap_analyze-all-async workspace_id="acme-api"
# -> {"workspace_id":"acme-api","job_id":"cde3602e-...","status":"started"}

# Resubmit while running: same job, no duplicate work
domainmap_analyze-all-async workspace_id="acme-api"
# -> {"job_id":"cde3602e-...","status":"running"}

# Poll progress (results grow as each root finishes)
domainmap_analyze-all-status workspace_id="acme-api" job_id="cde3602e-..."
# -> {"status":"running","results":[{"name":"web-app","entity_count":5201,"status":"ok"}, ...]}
# -> when done: {"status":"done", ..., "finished_at":"..."}
```

## domainmap-analyze-all-async-errors

- Missing `workspace_id`: HTTP 400 `"workspace_id is required"`. The `X-Ukar-Workspace` header does not replace the body field.
- Unknown `job_id`, or `workspace_id` with no batch history: HTTP 404. Job state lives in memory, so restarting `ukar-core` clears it.
- One failing root does not abort the batch. It sets `status:"error"` on that row in `results`, and remaining roots continue.
- `AnalyzeAllJobManager` uses a global fleet cap (`WithMaxConcurrent(1)`), separate from the single-root `analyze-async` pool (cap 2, CD-726).
- When the cap is full, a new workspace gets HTTP 429 with `Retry-After`, `{error, workspace_id, retry_after_seconds}`, and no `job_id`.
  The server never returns HTTP 202 with an empty `job_id` (CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT).
- A workspace with a running batch still gets the same `job_id` when the cap is full.
- On HTTP 429, wait with small jitter and retry. The server does not queue requests.

## domainmap-analyze-all-async-antipatterns

- Do not run synchronous `analyze-all` on a large multi-root workspace. The MCP client drops the connection (`"fetch failed"`) before completion.
- Do not poll `analyze-all-status` every sub-second. Poll every 10 to 30 seconds.
- Do not treat resubmission as an error. Receiving the same `job_id` with `status:"running"` confirms idempotency.
- Do not assume `status:"done"` means zero failures. Check `results[]` for rows with `status:"error"`.
