title: "ICG viewer - visual CMDB-style export (SVG, categories, GCP Console links)"
domain: tools
tags: [icg, viewer, cmdb, svg, gcp, visualization]
related_tools: [icg.graph-view, icg.env-workspace-link]
search_phrases:
  - "View the ICG graph visually instead of raw JSON"
  - "CMDB-style ICG viewer similar to Atlassian Insight"
  - "Open the GCP Console directly from an ICG resource"
  - "Category view of the infrastructure graph"
  - "icg.graph-view-export"

## icg.graph-view-export

`icg.graph-view-export` writes a self-contained HTML file with no external JS libraries. It shows a visual view of the ICG graph for one environment. The design follows the Atlassian CMDB/Insight style. BOC and infrastructure teams use it to read artifacts and configuration without raw JSON.

The file contains two views. A client-side button switches views with no server call:
- **Overview**: shows each entity as a node in category columns with real graph edges.
- **Category view**: shows one combined node per category. Each edge weight equals the count of relations across the boundary.

Click any node to open a side panel with name, type, `env`, and `compliance_status`. When data exists, the panel shows an "Open in GCP Console" button. This button opens the resource page in the GCP web console.

The layout is deterministic. Node positions depend only on the data, with no physics simulation. The same graph always creates the same drawing. `GET /ui/icg-graph?env=<env>` serves the same HTML live and writes no file to disk.

## icg.graph-view-export-parameters

`env` (string, required). The tool returns `{path, node_count, edge_count}`. `path` is the absolute path of `icg-graph.html` at the mapped workspace root (`icg.env-workspace-link`).

The live route reads `env` as a query parameter (`?env=prod`), not from a JSON body. It returns HTML directly (`Content-Type: text/html`), not JSON.

## icg.graph-view-export-example

`icg.graph-view-export env="prod"` writes `<workspace-dir>/icg-graph.html`. It returns `{path: "/.../icg-graph.html", node_count: 42, edge_count: 37}`. Open the file in a browser to see the overview by default. Click the category view button at the top to switch to the combined view.

`GET /ui/icg-graph?env=prod` shows the same page without exporting a file. Use it for quick checks with no `env`-to-workspace mapping.

## icg.graph-view-export-errors

- Empty `env`: returns HTTP 400 `"env is required"` for both the tool and the live route.
- Disk export with no workspace mapping via `icg.env-workspace-link`: returns HTTP 400 `"no workspace mapped for env %q — call icg.env-workspace-link first"`.
- The live route `GET /ui/icg-graph` does not need a workspace mapping. It writes no file to disk and works for any `env` that `icg.graph-view` serves.

## icg.graph-view-export-antipatterns

- **Do not confuse with `icg.graph-view`.** `icg.graph-view` returns only structured JSON (`{env, entities, edges}`) with no visual output. `icg.graph-view-export` reads that data internally and writes the HTML.
- **Do not expect a GCP Console link on every node.** Version 1 limits links to 10 `type_id` values with reliable URLs.
  Supported types: `service`, `cloud_function`, `bucket`, `pubsub_topic`, `pubsub_subscription`, `cloud_tasks_queue`, `bigquery_dataset`, `vpc`, `firestore_database`, and `redis`.
- Those 10 types only show a link when `Entity.Metadata` contains `project` and `region`. Today only Terraform/CAI import fills those fields reliably. Manual `icg.entity-register` calls usually do not set them.
- Three types never show a link by design: `service_account`, `cloud_scheduler_job`, and `artifact_registry`.
  `service_account` needs an unmodeled numeric unique ID. `cloud_scheduler_job` has only a list page. `artifact_registry` URLs depend on repo format. This is not a bug.
- Cloud SQL and IAM binding are not modeled types in ICG today. They have no node or link.
- **Do not expect force simulation or node dragging.** The layout is static and deterministic by design, like a CMDB schema diagram.
