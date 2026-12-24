---
title: "kanban-sprint - sprint lifecycle management"
domain: governance
tags: [kanban, sprint, activate, swap, cancel, conflict, update]
related_tools: [kanban_sprint-create, kanban_sprint-activate, kanban_sprint-update, kanban_sprint-swap, kanban_sprint-cancel, kanban_sprint-close, kanban_sprint-list, kanban_sprint-get, kanban_sprint-backlog, kanban_sprint-metrics, kanban_sprint-replan, kanban_sprint-conflict-detect]
search_phrases:
  - how to create and activate a kanban sprint
  - how to swap cards in an active frozen sprint
  - how to cancel or close a sprint
  - how to detect scope conflicts between sprints
  - how to get velocity metrics for a sprint
  - how to replan a sprint with carry-forward
---

## kanban-sprint-overview

A sprint is an iterative work container with FSM `planning` -> `active` -> `closed`. You can cancel a sprint from `planning` or `active`. `kanban_sprint-create` requires `id`, `name`, and `goal`. `kanban_sprint-activate` freezes the sprint scope. After activation, use `kanban_sprint-swap` to swap cards. Do not call `kanban_card-assign-sprint` directly on an active sprint; it returns 422 `ErrSprintFrozen`. `kanban_sprint-list` returns all sprints without parameters. `kanban_sprint-get id="SP-XXX"` returns sprint details. `kanban_sprint-backlog id="SP-XXX"` lists all cards regardless of status. `kanban_sprint-metrics id="SP-XXX"` returns `velocity_planned`, `velocity_actual`, cycle time per card, and throughput. `kanban_sprint-close` writes `ClosedAt` and sets `velocity_actual` to the count of `done` cards. `kanban_sprint-replan` keeps unfinished cards as carry-forward before close. `kanban_sprint-conflict-detect` finds cards assigned to multiple active sprints at the same time.

## kanban-sprint-parameters

- `kanban_sprint-create id="SP-050" name="SP-050 - feature X" goal="deliver feature X" velocity_planned=5`: `goal` is mandatory. An empty `goal` returns 400.
- `kanban_sprint-activate id="SP-050"`: takes no extra parameters and freezes scope.
- `kanban_sprint-swap id="SP-050" remove_card_id="CD-10" add_card_id="CD-20"`: performs an atomic card swap in an active sprint.
- `kanban_sprint-update id="SP-050" name="..." goal="..."`: updates fields while the sprint status is `planning`.
- `kanban_sprint-cancel id="SP-050"`: changes status to `cancelled` from `planning` or `active`.
- `kanban_sprint-conflict-detect`: takes no parameters and returns cross-sprint conflicts.

## kanban-sprint-example

```
# Create and activate a sprint
kanban_sprint-create id="SP-051" name="SP-051 - oracle guides" goal="19 oracle guides EP-108" velocity_planned=7
kanban_card-assign-sprint id="CD-200" sprint_id="SP-051"   # before activation
kanban_sprint-activate id="SP-051"                          # freezes scope

# Swap a card in an active sprint
kanban_sprint-swap id="SP-051" remove_card_id="CD-200" add_card_id="CD-201"

# Close and preserve carry-forward cards
kanban_sprint-replan id="SP-051"  # unfinished cards become carry-forward
kanban_sprint-close id="SP-051"

# Check metrics
kanban_sprint-metrics id="SP-051"
```

## kanban-sprint-errors

- Empty `goal` -> 400 `"goal is required"`.
- Missing sprint -> 404.
- `kanban_sprint-activate` outside `planning` -> 422 `ErrInvalidTransition`.
- `kanban_sprint-swap` on an inactive sprint -> 422 `ErrSprintFrozen`.
- `kanban_card-assign-sprint` on an active sprint -> 422 `ErrSprintFrozen` `"use kanban.sprint-swap"`.
- Negative `velocity_planned` -> 500 (unmapped `ErrInvalidVelocity`).
- `kanban_sprint-close` outside `active` -> 422 `ErrInvalidTransition`.
- Empty `id` -> 400 `"id is required"`.

## kanban-sprint-antipatterns

- Do not assign cards after activation. Use `kanban_sprint-swap` instead.
- Do not close a sprint without `kanban_sprint-replan` when carry-forward cards exist.
- Do not create a sprint without `goal`. The `goal` field is mandatory.
- Do not use `kanban_sprint-metrics` as a proxy for `done`. `velocity_actual` is accurate only after `kanban_sprint-close`.
- Do not reuse existing sprint IDs.
