---
title: "domainmap-view-export - interactive HTML graph for the Ukar domain map"
domain: tools
tags: [domainmap, view-export, graph, html, visualization, kanban, git-history, workspace-topology, orchestrator, component, contract, ukar-code]
related_tools: [domainmap_view-export]
search_phrases:
  - how to generate a visual graph of the Ukar domain map
  - how to export the domain map as interactive HTML
  - how to see which cards mention a package in the domain map
  - how to view git history of a package in the domain map graph
  - how to visualize orchestrator and component workspace topology
  - how to use rag search and domain map query inside the graph viewer
  - domainmap view-export graph html interactive workspace topology
---

## domainmap-view-export

`domainmap_view-export {workspace_id}` generates a self-contained HTML file (force-directed canvas, zero external dependencies).
It aggregates the domain map by package (the directory of `CodeEntity.File`), not by individual entity.
Nodes represent packages. Edges represent structural relations (`calls`, `implements`, `imports`, and similar) between different packages.
The builder excludes self-loops inside the same package.

Clicking a node opens a side panel with three sections:
1. Forward and reverse dependencies aggregated by target package.
2. Kanban items that mention the package ("Documented in", a heuristic rather than a structured index).
3. A trigger for the package git history.

The tool writes the HTML file inside the analyze base or workspace directory.
You can open it directly in a browser with no server or network.

When served live, the graph has two navigable levels:
- Group topology: Nodes represent workspaces (orchestrator plus components via `WorkspaceRepository.FindGroupMembers`).
  It shows three edge kinds:
  - `structural`: Parent-child relationship, always present.
  - `contract`: Verified provider-to-consumer link (`Contract.OwnerWorkspaceID` plus explicit `ContractDependent` registration).
  - `deploy-consumer`: Heuristic from free-text `Manifest.Consumers[]` (never validated against real workspaces).
- Package graph: Clicking a workspace node navigates to that workspace's package graph.
  The side panel shows a breadcrumb to return to the group topology.
  A `standalone` workspace has only itself in its group.

Live mode runs at `GET /ui/domainmap-graph?workspace_id=<id>[&group=1]` (same-origin, using existing `/ui/` auth bypass).
It requires no CORS configuration.
In live mode, the side panel adds live search (`rag.search` and `domainmap.query` toggle) and a `rag.snippet` form (path and line range).
All live calls use same-origin `fetch` to `/tools/*`.
The static disk export (`domainmap.view-export`) never includes those live features.
A `file://` page has no same-origin server, and `ukar-core` intentionally disables CORS.
Combining permissive CORS with loopback auth bypass would let any visited website query the local Ukar database without a token.

## domainmap-view-export-parameters

- `workspace_id` (required).
- `root` (optional): Directory where the tool writes `domainmap-graph.html`.
  Omit it to use the registered workspace directory.
  It must exist and resolve inside the analyze base or workspace directory, or the server returns HTTP 400 (CD-DOMAINMAP-ROOTS-HARDENING).
- `max_nodes` (optional, default 80): Top-N packages by entity count across all languages.
- `cluster_depth` (optional, default 2): Path segment count for visual color clusters.
  For example, `internal/app/kanban` with depth 2 joins cluster `internal/app`.
- `max_docs_per_node` (optional, default 10): Cap on correlated kanban items per node.
  The tool counts overflow items in `docs_omitted_count`.
- `max_commits_per_node` (optional, default 30): Cap on git commits per node.
  The tool counts overflow commits in `commits_omitted_count`.
- Response: `{path, node_count, edge_count, docs_omitted_count, commits_omitted_count}`.
  The response returns only the output file path, not the HTML body.

## domainmap-view-export-example

```
# Generate graph with defaults (max_nodes=80, cluster_depth=2)
domainmap_view-export workspace_id="UKAR"
# Returns: {path:"/Users/.../domainmap-graph.html", node_count:73, edge_count:141, docs_omitted_count:6, commits_omitted_count:0}

# Denser graph grouped by first path segment (for example, "internal" vs "ukar-mcp")
domainmap_view-export workspace_id="UKAR" max_nodes=150 cluster_depth=1

# Write to a specific directory (must exist inside analyze base or workspace directory)
domainmap_view-export workspace_id="UKAR" root="/Users/alice/Documents/DevLabs/typescript/ukar/docs"
```

## domainmap-view-export-errors

- Missing `workspace_id`: HTTP 400 `"workspace_id is required"`.
- `root` outside the analyze base and workspace directory: HTTP 400 `"invalid or out-of-base root"`.
- Missing workspace when you omit `root`: HTTP 400 `"workspace not found and root not provided"`.
- File write failure (permissions or disk): HTTP 500 `"write graph html failed"`.
  The message is fixed and never exposes raw OS errors.
- Missing git repository or missing `git` binary in `PATH`: Not an error.
  The tool omits `git` from each node JSON and finishes the export.

## domainmap-view-export-antipatterns

- Do not expect "Documented in" to act as an exact index.
  It uses a substring heuristic (full package path or final segment against epic, card, and cardtask title and description).
  False positives and false negatives are expected behavior, not bugs.
- Do not set `max_nodes` above 200 expecting a readable graph.
  Force simulation runs in O(n^2) time, so huge graphs slow down and look cluttered. Increase `cluster_depth` instead to reduce noise.
- Do not expect complex merge lanes in the v1 git history modal.
  It renders a simple vertical list with links to immediate parents, not full `git log --graph` lanes.
- Do not expect the exported HTML file to update automatically.
  It captures a static snapshot; rerun `domainmap_view-export` after major code or kanban changes.
