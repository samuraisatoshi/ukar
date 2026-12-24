---
title: "domainmap-views - named views (saved queries) in the Ukar domain map"
domain: tools
tags: [domainmap, view, saved-query, ukar-code]
related_tools: [domainmap_view, domainmap_view-get, domainmap_views]
search_phrases:
  - domainmap_view executes a saved query not a markdown report
  - how to list named views registered in the domain map
  - no tool exists to create a named view in the domain map
  - domainmap view view-get views saved query
---

## domainmap-views

`domainmap_view`, `domainmap_view-get`, and `domainmap_views` operate on named views.
A named view is a `(workspace_id, name, query)` row in table `dm_views`.
Named views are neither snapshots nor markdown reports.

- `domainmap_view workspace_id="W" name="N"` loads the saved `query` text for `name`.
  It runs that query on the same semantic search engine as `domainmap_query` and `domainmap_rag-search`.
  It returns matching entities in the slim shape of `domainmap_entity-list`.
- `domainmap_view-get workspace_id="W" name="N"` returns only the saved metadata (`name` and `query`).
  It does not execute the search, so you can inspect a view before running it.
- `domainmap_views workspace_id="W"` lists all named views registered for the workspace.

Known gap: no MCP tool creates a named view.
Only a direct SQL `INSERT` into Postgres populates `dm_views`.
An empty list from `domainmap_views` means no view exists yet, not a tool failure.

## domainmap-views-parameters

- `domainmap_view`:
  - `workspace_id` and `name` (required). Pass the view name from `dm_views.name`, not `view_id`.
  - Parameters `format`, `entity_type`, and `save` do not exist.
  - Returns `{count, items: [{fqn, kind, name}]}` (slim shape), never a markdown report.
- `domainmap_view-get`:
  - `workspace_id` and `name` (required).
  - Returns the raw view without running it: `{workspace_id, name, query}`.
- `domainmap_views`:
  - `workspace_id` (required). No `limit` parameter exists.
  - Returns `{views: [...]}` with no pagination.
  - The table has no `created_at` column, so row order does not guarantee newest first.

## domainmap-views-example

```
# Inspect what a view named "unimplemented-repos" does without running it
domainmap_view-get workspace_id="UKAR" name="unimplemented-repos"
# Returns: {workspace_id:"UKAR", name:"unimplemented-repos", query:"interfaces without concrete implementation in production"}

# Run the view - executes the saved query on the semantic engine and returns entities
domainmap_view workspace_id="UKAR" name="unimplemented-repos"
# Returns: {count:3, items:[{fqn:"...SomeRepo", kind:"interface", name:"SomeRepo"}, ...]}

# List all registered views
domainmap_views workspace_id="UKAR"
# Returns: {views:[{workspace_id:"...", name:"unimplemented-repos", query:"..."}, ...]} - [] if none exist yet
```

## domainmap-views-errors

- Empty `workspace_id` or `name` on `domainmap_view` or `domainmap_view-get`: HTTP 400 `"workspace_id and name are required"`.
- Unregistered `name` on `domainmap_view` or `domainmap_view-get`: HTTP 404. The view must already exist in `dm_views`.
- Workspace with no registered views on `domainmap_views`: Returns `{views: []}`. This is not an error.

## domainmap-views-antipatterns

- Do not expect `domainmap_view` to generate a markdown report of the domain map state.
  Use `domainmap_context-brief` for an aggregate summary (see `domainmap-governance.md`).
- Do not confuse `name` with a snapshot ID.
  A view is a reusable saved query; a snapshot is a count record (see `domainmap-lifecycle.md`).
- Do not try to create a view with `domainmap_view` or `domainmap_views`.
  They only run or list existing `dm_views` rows; insert new views directly in Postgres.
- Do not confuse `domainmap_view` with `domainmap.view-export`.
  Use `domainmap.view-export` for the interactive HTML graph (see `docs/oracle-guides/domainmap-view-export.md`).
