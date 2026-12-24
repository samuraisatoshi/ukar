title: "iac.config-dependency-map - Mermaid graph of config keys for a domain (required keys marked *, mutable keys ~). Returns {mermaid}"
namespace: oracle
domain: tools
tags: [iac, config, dependency, map, mermaid, graph]
related_tools: [iac.config-manage, iac.config-upsert, iac.config-matrix, iac.config-parity, iac.config-promote, iac.config-preflight, iac.domain-init, iac.domain-list, iac.domain-get, iac.domain-plan, iac.domain-dependency-order, iac.drift-detect, iac.drift-latest, iac.apply, iac.mark-drifted, iac.fail, iac.viz-topology, iac.viz-config-graph, iac.viz-parity-matrix, iac.viz-drift-dashboard, iac.state-bootstrap, iac.fence-audit, iac.mutable-fields-audit, iac.pipeline-generate-ado, iac.viz-consumer-map, iac.viz-publish-all, iac.config-schema-init, iac.config-schema-sync, iac.workspace-new, iac.workspace-list, iac.workspace-select, iac.workspace-delete, iac.secret-seed, iac.param-seed]
search_phrases:
  - "How do I generate a Mermaid config dependency graph for a domain?"
  - "Get a config key dependency map with required and mutable markers"
  - "Retrieve the Mermaid diagram of config keys for an iac workspace"
  - "Show required (*) and mutable (~) config keys for a domain"

## iac-config-dependency-map
The `iac.config-dependency-map` tool returns a Mermaid diagram of config keys for a domain.
The diagram marks required keys with `*` and mutable keys with `~`.
The JSON response returns the graph code in the `mermaid` field.

## iac-config-dependency-map-parameters
| Name | Type | Required | Notes |
|------|------|----------|-------|
| `domain` | string | Yes | Domain identifier for config mapping. |
| `workspace_dir` | string | Yes | Workspace directory path holding the domain. |

The input validator rejects any request that omits a mandatory parameter.

## iac-config-dependency-map-example
**Request (cURL)**

```bash
curl -X POST http://<host>/tools/iac.config-dependency-map \
  -H "Content-Type: application/json" \
  -d '{
        "domain": "my-service",
        "workspace_dir": "/home/user/workspaces/projectA"
      }'
```

**Expected response**

```json
{
  "mermaid": "graph TD\n  configA[*] --> configB[~]\n  configB --> configC"
}
```

The `mermaid` value holds the generated diagram for the given domain and workspace.

## iac-config-dependency-map-errors
The source code defines no tool-specific errors.
When input validation fails (missing parameters or wrong types), the framework returns HTTP 400 with a validation message.

## iac-config-dependency-map-antipatterns
- **Do not omit `domain` or `workspace_dir`.** Both fields are mandatory. Missing fields cause request rejection.
- **Do not use an HTTP method other than POST.** The router registers this endpoint for `POST` only.
- **Do not send a missing or unreadable workspace path.** The service skips directory existence checks, which can cause internal errors or incomplete diagrams.
- **Do not expect extra response fields.** The response contains only `mermaid`.
