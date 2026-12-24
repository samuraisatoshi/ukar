---
title: "system-lifecycle — healthcheck and bootstrap for the Ukar environment"
domain: tools
tags: [healthcheck, bootstrap, lifecycle, system, ukar-system]
related_tools: [healthcheck, bootstrap]
search_phrases:
  - how to check health of Ukar MCP servers
  - how to bootstrap the Ukar environment from scratch
  - how to diagnose offline MCP servers in Ukar
  - how to bootstrap a new Ukar workspace
  - how to verify all Ukar components work
  - what Ukar healthcheck returns
---

## system-lifecycle

These `ukar-system` tools manage the Ukar environment lifecycle:

- `healthcheck`: checks health for all Ukar components. It covers MCP servers (`ukar-core`, `ukar-data`, `ukar-kanban`, `ukar-infra`, `ukar-security`, `ukar-system`, `ukar-workspace`), Postgres with pgvector, Ollama, and external dependencies. It returns status (`ok|degraded|down`) and latency for each component.
- `bootstrap`: initializes or re-initializes an Ukar workspace. It creates directories, base configuration, and missing Postgres schemas, and checks prerequisites. Run it on first setup or after a reset.

## system-lifecycle-parameters

- `healthcheck`: requires `workspaceId`. Optional: `component` (single target such as `"ukar-data"`, `"postgres"`, `"ollama"`) and `timeout_seconds` (default 10s per component). Returns `{overall: "ok|degraded|down", components: [{name, status, latency_ms, details}]}`.
- `bootstrap`: requires `workspaceId`. Optional: `force` (re-initializes an existing workspace; use with caution) and `dry_run` (simulates without writing). Returns `{steps: [{name, status, message}], overall_status: "success|partial|failed"}`.

## system-lifecycle-example

```
# Check health of all components
healthcheck workspaceId="UKAR"
# Returns:
# {
#   overall: "degraded",
#   components: [
#     {name:"ukar-core", status:"ok", latency_ms:3},
#     {name:"ukar-data", status:"ok", latency_ms:5},
#     {name:"ollama", status:"degraded", latency_ms:1240, details:"embedding model response slow"},
#     {name:"ukar-infra", status:"ok", latency_ms:2}
#   ]
# }

# Check one component
healthcheck workspaceId="UKAR" component="postgres"
# Returns: {name:"postgres", status:"ok", latency_ms:1, details:"pgvector extension active, 76 oracle chunks indexed"}

# Simulate bootstrap for a new workspace
bootstrap workspaceId="NEW_WORKSPACE" dry_run=true
# Returns: {steps:[{name:"check-pg-schema", status:"pending",...},...], overall_status:"dry_run"}

# Run bootstrap
bootstrap workspaceId="NEW_WORKSPACE"
# Returns: {steps:[{name:"create-pg-schema", status:"ok",...},{name:"init-rag-index", status:"ok",...},...], overall_status:"success"}
```

## system-lifecycle-errors

- Invalid `component` in `healthcheck` returns 422 (`"unknown component"`).
- When `ukar-core` does not respond, `healthcheck` returns `{overall: "down", components: [...]}` rather than an HTTP error.
- `bootstrap` on an existing workspace without `force=true` returns 409 (`"workspace already bootstrapped"`).
- `bootstrap` with `force=true` re-initializes structure without deleting existing data.
- Missing dependencies (Postgres offline or incompatible schema) return `{overall_status: "failed", steps: [{name:"check-pg", status:"failed", message:"connection refused"}]}`.

## system-lifecycle-antipatterns

- Do not poll `healthcheck` in a tight loop. High-frequency polling loads components unnecessarily.
- Run `healthcheck` at the start of long sessions when you suspect instability. It catches degraded components early.
- Do not run `bootstrap force=true` on an active workspace without review. It can overwrite custom settings.
- When `overall` is `"degraded"`, inspect the affected component first. Ollama degradation affects RAG, not kanban or gate checks.
