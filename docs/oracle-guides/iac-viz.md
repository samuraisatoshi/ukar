---
title: "iac-viz - Visualize infrastructure topology, drift, and parity"
domain: tools
tags: [iac, viz, topology, drift, parity, pipeline, ado, ukar-infra]
related_tools: [iac_viz-topology, iac_viz-drift-dashboard, iac_viz-config-graph, iac_viz-consumer-map, iac_viz-parity-matrix, iac_viz-publish-all, iac_pipeline-generate-ado]
search_phrases:
  - how to visualize Ukar infrastructure topology
  - how to generate an infrastructure drift dashboard
  - how to view the configuration and dependency graph across domains
  - how to check configuration parity across environments
  - how to generate an ADO pipeline for an infrastructure domain
  - how to publish all infrastructure visualizations at once
---

## iac-viz

Use these tools to render infrastructure visualizations and generate pipeline artifacts.

- **Topology:** `iac_viz-topology workspaceId="W"` renders the dependency graph across all domains as markdown or mermaid.
- **Drift:** `iac_viz-drift-dashboard workspaceId="W"` creates a drift status dashboard per domain (last check, drifted resources, severity).
- **Config:** `iac_viz-config-graph workspaceId="W" domain="<dom>"` renders the resource relationship graph inside one domain.
- **Consumers:** `iac_viz-consumer-map workspaceId="W"` shows which domains and services consume which infrastructure resources across domains.
- **Parity:** `iac_viz-parity-matrix workspaceId="W"` builds a configuration parity matrix across environments (`dev`, `staging`, `prd`) and highlights differences.
- **Publish:** `iac_viz-publish-all workspaceId="W"` runs all visualizations above and saves artifacts to `docs/infra-viz/`.
- **ADO pipeline:** `iac_pipeline-generate-ado workspaceId="W" domain="<dom>"` writes the Azure DevOps YAML pipeline with `plan` and `apply` stages.

## iac-viz-parameters

- `iac_viz-topology`, `iac_viz-drift-dashboard`, `iac_viz-consumer-map`, `iac_viz-parity-matrix`, and `iac_viz-publish-all`: `workspaceId` is mandatory. `format` is optional (`markdown` or `mermaid`, default `markdown`).
- `iac_viz-config-graph`: `workspaceId` and `domain` are mandatory. `format` is optional.
- `iac_viz-parity-matrix`: `workspaceId` is mandatory. `envs` is an optional list (default `["dev","staging","prd"]`).
- `iac_pipeline-generate-ado`: `workspaceId` and `domain` are mandatory. `output_path` is optional (default `deploy/<domain>/ado-pipeline.yaml`).

## iac-viz-example

```
# Full infrastructure topology
iac_viz-topology workspaceId="UKAR" format="mermaid"
# Returns: mermaid diagram with nodes as domains and edges as dependencies

# Drift dashboard
iac_viz-drift-dashboard workspaceId="UKAR"
# Returns: markdown table with domain, last drift, drifted resources, and severity

# Configuration graph for one domain
iac_viz-config-graph workspaceId="UKAR" domain="ukar-core"

# Consumer map
iac_viz-consumer-map workspaceId="UKAR"
# Returns: map showing which services depend on which cloud resources

# Parity matrix for dev, staging, and prd
iac_viz-parity-matrix workspaceId="UKAR"
# Returns: table of differing fields across environments (for example, min_instances=0 in dev and 2 in prd)

# Publish all visualizations at once
iac_viz-publish-all workspaceId="UKAR"
# Saves: docs/infra-viz/topology.md, drift-dashboard.md, consumer-map.md, parity-matrix.md

# Generate an ADO pipeline for a domain
iac_pipeline-generate-ado workspaceId="UKAR" domain="ukar-core"
# Creates: deploy/ukar-core/ado-pipeline.yaml with plan (PR trigger) and apply (main trigger) stages
```

## iac-viz-errors

- `iac_viz-drift-dashboard` without prior drift detection returns an empty dashboard with `"no drift history — run iac_drift-detect for each domain"`.
- `iac_viz-parity-matrix` with an environment missing Terraform state returns `404` for that environment and continues with the others.
- `iac_viz-config-graph` on an uninitialized domain returns `404`.
- `iac_pipeline-generate-ado` without an Azure provider returns `422` `"Azure DevOps org not configured for workspace"`.
- `iac_viz-publish-all` saves artifacts even when some visualizations fail. It returns a list of `{viz, status, path}`.

## iac-viz-antipatterns

- Do not use `iac_viz-publish-all` instead of human review. Generated artifacts support analysis and do not replace decisions.
- Do not commit `docs/infra-viz/` artifacts as the source of truth. Regenerate them whenever state changes.
- Do not read `iac_viz-drift-dashboard` without a recent `iac_drift-detect` run. The dashboard shows history, not current state.
- Do not edit the YAML from `iac_pipeline-generate-ado` manually. Make changes in the manifest because each run overwrites the file.
