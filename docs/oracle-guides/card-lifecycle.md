title: card lifecycle guide
namespace: oracle
tags: [card, lifecycle, create, move, assign, close, brief, doing, review, tested, done, next-step, epic, filters]
domain: governance
search_phrases:
  - card lifecycle FSM backlog grooming ready doing review tested done
  - kanban card status transitions next-step oracle governance
  - card create move assign close epic sprint agent criteria

## card-lifecycle
The card FSM in `domain/kanban/governance.go` runs `backlog -> grooming -> ready -> doing -> review -> tested -> done`.
Side branches are `blocked` (reachable from `doing` and `review`) and `discarded` (terminal).
No direct `review -> done` edge exists. The `verify` intent moves `review -> tested`, and only `tested` moves to `done`.
Any other transition returns `ErrInvalidTransition` with `"kanban: invalid status transition"` and HTTP 422.
Every card belongs to one workspace. Run `kanban_next-step` before every action to get the exact next instruction.
The API error envelope is always JSON `{"error": message}`.

## card-lifecycle-create
`kanban_card-create` accepts `workspace_id`, `id`, `title`, `description`, `priority`, and `criteria` (string array).
Validation runs in this order:
- Missing or unresolved `workspace_id` returns 400 `"workspace_id obrigatorio"`.
- Empty `title` returns 400 `"title is required"`.
- Empty `id` generates an automatic ID in the repository.
- Valid `priority` values are `low`, `medium`, `high`, and `critical`. Invalid values return 422 `"kanban: invalid priority"`.

Example: `kanban_card-create id="CD-100" workspace_id="UKAR" title="fix: login timeout" priority="high"`.
The tool returns the slim card: `id`, `workspace_id`, `title`, `status`, `priority`, `epic_id`, `sprint_id`, `agent`, `description`, `criteria`, and `created_at`.

## card-lifecycle-move-to-doing
`kanban_card-move` accepts `id`, `to`, `workspace_id`, `force`, and `reason`.
Empty `id` or `to` returns 400 `"id and to are required"`.
Moving to `doing` checks preconditions in this order (all return HTTP 422):
- `ErrNotGroomed`: `"kanban: card is not groomed (needs scope doc and >= 2 criteria)"`.
- `ErrNoSprint`: `"kanban: card must be assigned to a sprint before doing"`.
- `ErrNoAgent`: `"kanban: card must have an assigned agent before doing"`.
- `ErrNoCardTasks`: `"kanban: card must have at least 1 task before doing — run cardtask_decompose to decompose"`.
- `ErrDependencyOpen`: `"kanban: card has unresolved dependencies"`.

Follow this sequence to enter `doing`:
1. Move the card to `grooming`.
2. Link a scope doc and add at least 2 criteria.
3. Run `kanban_grooming-validate`.
4. Move the card to `ready`.
5. Assign an agent with `kanban_card-assign`.
6. Assign a planning sprint with `kanban_card-assign-sprint`.
7. Decompose tasks with `cardtask_decompose`.
8. Move the card to `doing`.

When a column exceeds its WIP limit, the tool returns `ErrWipExceeded` `"kanban: WIP limit exceeded for column"` with HTTP 422.

## card-lifecycle-move-to-review-done
Moving to `review` requires at least one met acceptance criterion (AC).
Otherwise, the tool returns `ErrNoACsMet` `"kanban: at least one acceptance criterion must be met before review"` with HTTP 422.
Cards with zero criteria bypass this gate.

The freshness gate raises `ErrReviewGateStale`: `"kanban: review gate: stale artifacts — run domainmap + RAG index + update vault doc before review"`.
No handler maps this error, so the API returns HTTP 500 `"internal error"`.
Pass `force=true` with a non-empty `reason` to bypass it. Passing `force=true` without `reason` returns 400 `"force=true requires a non-empty reason"`.

Do not move directly from `review` to `done`. The `verify` intent moves `review -> tested`. Only `tested` moves to `done`.

The `done` gate checks three conditions:
- `ErrCriteriaNotMet`: `"kanban: all acceptance criteria must be met before done"` (422). `AllCriteriaMet` is `false` when the card has zero criteria.
- `ErrScopeDocStale`: `"kanban: scope doc not marked as implemented — update ## Status before closing"`. No handler maps this error, so it returns HTTP 500.
- `ErrGateNotMet`: `"kanban: required gate not met for phase"` (422).

Read card state with `kanban_card-get id="CD-100"` (`status`, `criteria`, `sprint`, `agent`, `git_phase`).
Use `kanban_card-brief id="CD-100"` for a compact summary.
Close the card with `kanban_card-close`.

## card-lifecycle-next-step
`kanban_next-step card_id="CD-100"` is the governance oracle.
Empty `card_id` returns 400 `"card_id is required"`. A missing card returns 404.
The tool returns `Action {intent, to_status, description, blocked, tool, args, advisory, kb_hint}`.

Intents by status:
- `backlog` and ungroomed `grooming`: `"groom"` (blocked in `grooming` until scope doc and >= 2 criteria exist).
- Groomed `grooming`: `"grooming-validate"` (tool `kanban.grooming-validate`).
- `ready`: `"implement"` or `"prepare"` (blocked with `"Cannot start: <error>"` when sprint or task gates fail).
- `doing`: `"review"`.
- `review`: `"verify"` (moves to `tested`).
- `blocked`: `"unblock"`.
- `tested` with open ACs: `"complete"` blocked with `"All acceptance criteria must be met before done."`.
- `tested` with all ACs met: `"complete"`.

Run `kanban_next-step` before every action and after every transition.

## card-lifecycle-assign-epic
`kanban_card-assign` dispatches on the first non-empty field among `agent`, `sprint_id`, and `epic_id`.
- Empty `id` returns 400 `"id is required"`.
- Omitting all three fields returns 400 `"one of agent, sprint_id, epic_id is required"`.

Link an existing epic (from `kanban_epic-create`) with `kanban_card-assign-epic id="CD-100" epic_id="EP-XXX"`.
An epic groups a product initiative. A sprint groups an execution iteration. An agent identifies the owner.
Assigning a card to an active sprint returns `ErrSprintFrozen` (see `errors-card-lifecycle`).

## card-lifecycle-filters
`kanban_card-list` accepts combinable filters: `status` (for example, `doing`, `ready`, `review`, `tested`), `sprint_id`, `epic_id`, `assignee`, and `workspace_id`.

Examples:
- `kanban_card-list status="doing"` lists work in progress.
- `kanban_card-list sprint_id="SP-XXX"` lists cards in a sprint.
- `kanban_card-list epic_id="EP-XXX"` lists cards in an initiative.

Without filters, the tool returns all cards in the active workspace.
List calls return slim cards for session context efficiency.

## errors-card-lifecycle
The error envelope is `{"error": message}`. For any status >= 500, the API replaces the detail with `"internal error"`.
- Invalid request JSON returns 400 `"invalid JSON: <error>"`.
- Oversized request body returns 413 `"request body too large"`.
- `ErrNotFound` `"kanban: not found"` returns 404.
- `ErrCollision` returns 409.
- Mapped HTTP 422 sentinels: `ErrInvalidTransition`, `ErrWipExceeded`, `ErrNotGroomed`, `ErrNoSprint`, `ErrNoAgent`, `ErrNoCardTasks`, `ErrDependencyOpen`, `ErrCriteriaNotMet`, `ErrNoACsMet`, `ErrGateNotMet`, `ErrInvalidPriority`, `ErrEmptyCardID`, `ErrEmptyTitle`, `ErrSprintGoalRequired`, and `ErrSprintFrozen` (`"kanban: sprint scope is frozen — use kanban.sprint-swap to exchange cards in an active sprint"`).
- `ErrReviewGateStale` and `ErrScopeDocStale` are unmapped and return HTTP 500 `"internal error"`.
