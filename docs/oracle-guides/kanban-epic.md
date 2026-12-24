---
title: "kanban-epic - create and manage the epic lifecycle"
domain: governance
tags: [kanban, epic, create, start, approve, complete, list]
related_tools: [kanban_epic-create, kanban_epic-start, kanban_epic-approve, kanban_epic-complete, kanban_epic-get, kanban_epic-list, kanban_epic-update, kanban_epic-delete]
search_phrases:
  - how to create an epic in kanban
  - how to start and approve an epic
  - how to complete an epic after all cards are done
  - how to list workspace epics
  - how to link cards to an epic
---

## kanban-epic-overview

An epic groups related cards with the FSM `backlog -> in_progress -> pending_approval -> done` (in `internal/domain/kanban/epic.go`).

- `kanban_epic-create` requires `id` and `title`. It accepts optional `description` and `priority`.
- `kanban_epic-start id="EP-XXX"` moves an epic from `backlog` to `in_progress`.
- `kanban_epic-complete id="EP-XXX"` moves an epic from `in_progress` to `pending_approval`.
- Before transition, `kanban_epic-complete` runs `CD-EPIC-ADVERSARIAL-GATE`. `AntagonistService.Challenge` tests the union of epic `Sprint.Invariants` against the artifact ledger (`kanban_epic-artifact-list`).
- Only an explicit refutation blocks the transition (HTTP 422 `"kanban: epic adversarial gate refuted the epic's produced artifacts against its declared invariants: <findings>"`). An indeterminate verdict or unwired gate fails open, matching the cardtask antagonist gate.
- `kanban_epic-approve id="EP-XXX" by_human=true` runs only from `pending_approval` (never `in_progress`) and moves the epic to `done`.
- `kanban_epic-approve` requires `by_human=true`. Without it, the tool returns HTTP 422 `"epic approval requires an explicit human actor"`.
- Always run the sequence in order: `start -> complete -> approve`.
- `kanban_epic-list` returns all epics in the workspace.
- `kanban_epic-get id="EP-XXX"` returns full fields: status, `started_at`, `approved_at`, and linked cards.
- `kanban_epic-update id="EP-XXX" title="..." description="..."` updates an epic in `backlog` or `in_progress`.
- `kanban_epic-delete` deletes the epic and removes links without deleting the cards.

## kanban-epic-parameters

- `kanban_epic-create id="EP-108" title="Oracle Guide Expansion" description="..." priority="high"`: `id` and `title` are required.
- `kanban_epic-approve id="EP-108" by_human=true`: `by_human` is a required boolean flag.
- `kanban_epic-complete id="EP-108"`: takes no extra parameters.
- `kanban_card-assign-epic id="CD-XXX" epic_id="EP-108"`: links a card to the epic (card cluster tool). This does not change the card status.
- `kanban_epic-list`: takes no parameters.

## kanban-epic-example

```
# Create and start an epic
kanban_epic-create id="EP-110" title="Oracle Guides Expansion - ukar-code" priority="high"
kanban_epic-start id="EP-110"

# Link cards
kanban_card-assign-epic id="CD-200" epic_id="EP-110"
kanban_card-assign-epic id="CD-201" epic_id="EP-110"

# Complete after all cards are done (in_progress -> pending_approval)
kanban_epic-complete id="EP-110"

# Approve from pending_approval only (requires human confirmation)
kanban_epic-approve id="EP-110" by_human=true

# Query
kanban_epic-get id="EP-110"
kanban_epic-list
```

## kanban-epic-errors

- Duplicate `id`: returns 409 (or 422, depending on implementation).
- `kanban_epic-approve` without `by_human=true`: returns 422 `"epic approval requires an explicit human actor"`.
- `kanban_epic-approve` outside `pending_approval` (including `in_progress`): returns 422 `"invalid status transition"`. `Epic.CanApprove()` confirms this rule.
- `kanban_epic-complete` from `backlog` (without `start`): returns 422 `"invalid status transition"`. From `in_progress`, it runs the adversarial gate.
- `kanban_epic-complete` refuted by `CD-EPIC-ADVERSARIAL-GATE`: returns 422 `"kanban: epic adversarial gate refuted the epic's produced artifacts against its declared invariants: <findings>"`. Fix the artifacts in `kanban_epic-artifact-list` to satisfy the declared sprint invariants.
- `kanban_epic-get` with an unknown ID: returns 404.
- Invalid `priority`: returns 422 `"invalid priority"`.

## kanban-epic-antipatterns

- Do not call `kanban_epic-approve` before `kanban_epic-complete`. Approve accepts `pending_approval` only. Always follow `start -> complete -> approve`.
- Do not approve without `by_human=true`. The flag is required and HTTP 422 has no workaround.
- Do not delete an epic with linked active cards. Unlink the cards first.
- Do not confuse `kanban_epic-complete` with `kanban_card-close`. They are independent operations.
- Do not leave out `id` when you create an epic. Call `kanban_epic-list` first to avoid duplicate IDs.
