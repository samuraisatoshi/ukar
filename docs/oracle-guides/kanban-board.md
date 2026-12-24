---
title: "kanban-board - view and maintain the board"
domain: tools
tags: [kanban, board, wip, stats, gc, view]
related_tools: [kanban_board-view, kanban_board-wip, kanban_board-stats, kanban_board-gc]
search_phrases:
  - how to view all cards on the kanban board
  - how to list cards in doing and review status
  - how to get board statistics
  - how to clean orphan cards from the board
  - how many cards are in each status
---

## kanban-board

`kanban_board-view` returns the full board grouped by status (`backlog`, `grooming`, `ready`, `doing`, `review`, `tested`, `done`, `blocked`, `discarded`). Use it for a complete overview of work.
`kanban_board-wip` returns only active cards (`doing`, `review`, `blocked`). Use it instead of `kanban_board-view` when you need only work in progress.
`kanban_board-stats` returns counts by status and totals (`{ByStatus, Total, Done}`) without card details. Use it for dashboards and quick metrics.
`kanban_board-gc` runs garbage collection. It deletes cards in `discarded` older than N days and removes orphan references.

## kanban-board-parameters

All board tools take zero required parameters. They accept optional workspace selection via header.
`kanban_board-view` accepts optional sprint or epic filters depending on proxy implementation.
`kanban_board-gc` accepts an optional `days` retention threshold for discarded cards.
`kanban_board-stats` returns `{ByStatus: {backlog:N, doing:N, ...}, Total:N, Done:N}`.

## kanban-board-example

```
# Full board overview
kanban_board-view

# Active WIP only (doing + review + blocked)
kanban_board-wip

# Quick metrics without card lists
kanban_board-stats
# Response: {"ByStatus":{"backlog":12,"doing":2,"done":450,...},"Total":480,"Done":450}

# Clean up discarded cards
kanban_board-gc
```

## kanban-board-errors

`kanban_board-view` and `kanban_board-wip` do not return an error on an empty board. They return an empty list for each status.
`kanban_board-gc` succeeds silently when no cards qualify for deletion. Check `kanban_board-stats` before and after to confirm.
On servers with workspace isolation, an unknown workspace returns HTTP 404.

## kanban-board-antipatterns

- Do not call `kanban_board-view` in a loop to check one card. Call `kanban_card-get` directly.
- Do not confuse `kanban_board-stats` (counts) with `kanban_board-wip` (active card list).
- Do not run `kanban_board-gc` in production before you inspect which cards it deletes.
- Call `kanban_board-wip` at session start to check active work instead of `kanban_board-view`.
