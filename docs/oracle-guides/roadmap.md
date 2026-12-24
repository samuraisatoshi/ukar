---
title: "roadmap — strategic planning for releases and items"
domain: tools
tags: [roadmap, release, item, epic, cost, planning]
related_tools: [roadmap_item-create, roadmap_item-get, roadmap_item-list, roadmap_item-update, roadmap_item-complete, roadmap_item-add-epic, roadmap_release-create, roadmap_release-get, roadmap_release-list, roadmap_release-update, roadmap_release-delete, roadmap_view, roadmap_cost-rollup]
search_phrases:
  - how to create roadmap releases and items
  - how to link an epic to a roadmap item
  - how to view the full workspace roadmap
---

## roadmap

Roadmap organizes strategic planning as `releases -> items -> epics`. `roadmap_release-create` creates a release. `roadmap_release-list` lists all releases. `roadmap_release-get` returns one release. `roadmap_release-update` and `roadmap_release-delete` manage release lifecycle. `roadmap_item-create` adds an item to a release. `roadmap_item-get`, `roadmap_item-list`, `roadmap_item-update`, and `roadmap_item-complete` manage items. `roadmap_item-add-epic` links an epic to an item. `roadmap_view` renders the full roadmap as structured markdown. `roadmap_cost-rollup` sums tokens and USD cost across releases, items, epics, and cards, counting each epic once.

## roadmap-parameters

`roadmap_release-create` requires `workspaceId`, `title`, and `version`. It accepts optional `description`. `roadmap_item-create` requires `workspaceId`, `releaseId`, and `title`. It accepts optional `description`. `roadmap_item-add-epic` requires `id` (the item ID) and `epicId`. Do not pass `itemId`. (`CD-ROADMAP-ADDEPIC-CASING-BUG` fixed an earlier `epic_id`/`epicId` mismatch.) `roadmap_view` requires `workspaceId`. `roadmap_cost-rollup` requires `workspaceId` and sums `token_record` events across epics linked to items.

## roadmap-example

```text
# Create a release
roadmap_release-create workspaceId="UKAR" title="v2.0 — Oracle Expansion" version="2.0.0"

# Create an item
roadmap_item-create workspaceId="UKAR" releaseId="rel-abc" title="EP-108 Oracle guides ukar-kanban"

# Link an epic to the item
roadmap_item-add-epic id="item-xyz" epicId="EP-108"

# View the roadmap
roadmap_view workspaceId="UKAR"

# Cost rollup (tokens and USD cost)
roadmap_cost-rollup workspaceId="UKAR"
# Returns: {releases:[{name:"v2.0", items:[{title:"...", epics:[{id:"EP-108", tokens:45000, cost_usd:0.12}]}]}], totals:{...}}

# List releases
roadmap_release-list workspaceId="UKAR"
```

## roadmap-errors

`roadmap_release-create` missing `workspaceId`, `title`, or `version` returns 400. A missing `workspaceId` returns 404. `roadmap_item-create` with a missing `releaseId` returns 404. `roadmap_item-complete` on an already completed item returns 422. `roadmap_release-delete` with linked items returns 422. Delete the items first. `roadmap_cost-rollup` with no `token_record` events returns zeros, not an error.

## roadmap-antipatterns

Do not use roadmap in place of kanban. Kanban tracks execution (cards, sprints, tasks). Roadmap tracks high-level strategic plans. Do not link one epic to multiple roadmap items by accident. `roadmap_cost-rollup` counts each epic only once. Do not create empty releases. A release without items adds no value to `roadmap_view`.
