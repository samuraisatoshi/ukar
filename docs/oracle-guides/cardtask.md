---
title: "cardtask domain guide"
namespace: oracle
tags: [cardtask, decompose, list, dispatch, move, integrate, validate, tasks, agent, worktree, contract, fsm, synthesize, integration-brief, rlm, context-rot]
domain: governance
related_tools: [cardtask_decompose, cardtask_list, cardtask_dispatch, cardtask_move, cardtask_integrate, cardtask_validate, cardtask_create, cardtask_get, cardtask_update]
search_phrases:
  - cardtask decompose dispatch integrate validate FSM draft ready doing
  - kanban cardtask workflow execution unit agent worktree contract
  - cardtask create list move validate integrated card lifecycle
  - cardtask synthesize integration brief conflict validation report before integrate
---

## cardtask
A CardTask is the atomic execution unit inside a kanban card.
The FSM in `domain/cardtask/cardtask.go` runs `draft -> ready -> doing -> validated -> integrated`.
Back edges are `ready -> draft`, `doing -> ready`, and `validated -> doing`. The `integrated` state is terminal.
An invalid transition returns `ErrInvalidTransition` `"cardtask: transition not allowed by FSM"` with HTTP 422.

Follow this sequence: decompose, list, move to `ready`, dispatch, execute, validate, and integrate.

Error mapping uses `cardTaskErr` (`CD-CARDTASK-DECOMPOSE-500`, 2026-08-15):
- `ErrNotFound` maps to 404.
- Validation sentinels map to 422.
- `ErrNotAllValidated`, `ErrConflictsUnresolved`, and `ErrDuplicate` map to 409.
- Only true internal failures return 500.
- Duplicate IDs in `cardtask_create` or `cardtask_decompose` return 409 `"cardtask: task already exists"`.
- `cardtask_validate` outside `doing` returns 422 `"validate: task <id> is <status> — must be doing"`, wrapping `ErrInvalidTransition`.

Each CardTask must map to exactly 1 atomic DDD unit (`CD-CARDTASK-ATOMIC-CONTRACT`, 2026-08-15).
`NewTaskContract` checks atomicity during construction for both `create` and `decompose`.
It rejects umbrella `unit_name` or `acceptance_criteria` values with `ErrNonAtomicUnit` `"cardtask: unit is not atomic"` (422).
The constructor does not revalidate persisted contracts.

## cardtask-decompose
`cardtask_decompose` accepts `card_id` and optional `units` (`{type, name, preconditions, postconditions, allowed_tools}`).
- Empty `card_id` returns 400 `"card_id is required"`.
- Invalid non-empty `unit.type` (outside `aggregate`, `class`, `interface`) returns 422 `"unit.type must be aggregate, class, or interface — got: <type>"`.
- Empty `unit.type` defaults to `class`.
- When you omit `units`, the service creates one task per card acceptance criterion.
- When both `units` and ACs are missing, it returns `"cardtask.decompose: no units — supply Units or add AC to Card <id>"` (unmapped, HTTP 500).
- A missing card returns `kanban.ErrNotFound` (404).

Task IDs follow `<CardID>-T01`, `<CardID>-T02`, and start in `draft` with a `TaskContract`.
The tool returns the array of created CardTasks.

### Idempotency (`CD-CARDTASK-DECOMPOSE-500`)
Per-task `Save` is not transactional across the batch.
If an earlier run stopped after creating `<CardID>-T01`, run `cardtask_decompose` again.
It keeps existing tasks (first-write-wins on the contract), creates missing tasks, and returns the full list without HTTP 500.

### Atomicity (`CD-CARDTASK-ATOMIC-CONTRACT`)
`NewTaskContract` rejects `unit_name` values that contain `" + "`, `","`, `";"`, `" & "`, or `" e "`.
The last three separators require spaces on both sides, so `"/"` and `"."` in qualified names never trigger the guard.
Violations return `ErrNonAtomicUnit` (422): `"unit_name ... looks like a list of units (contains ...) — a CardTask must cover exactly one DDD unit; split this into N atomic TaskContracts, one per unit"`.

- More than 6 items in `acceptance_criteria` (`maxAcceptanceCriteria`) returns `ErrNonAtomicUnit` (422): `"... acceptance_criteria exceeds the max of 6 for one atomic task — split into multiple atomic TaskContracts"`.
- Exact duplicates return `ErrNonAtomicUnit` (422): `"duplicate acceptance_criteria ... — remove the duplicate, or if it belongs to a different unit of work split it into its own atomic TaskContract"`.
- Valid `unit_name` examples: `"domain/order.OrderService"`, `"internal/app/billing.InvoiceCalc"`.
- Invalid `unit_name` examples: `"OrderService + PaymentService"` (split into 2 tasks) and `"Foo, Bar"` (split into 2 tasks).

When you omit `units`, `deriveUnitsFromAC` calls `sanitizeUnitName` to strip edge punctuation (such as `","` or `";"`) before building `UnitHint`.
This prevents self-inflicted failures against the strict guard. The strict guard applies only to caller-supplied `unit_name` values.

## cardtask-list
`cardtask_list card_id="CD-100"` returns all tasks for the card in creation order.
Each item contains `id`, `title`, and `status` (`draft`, `ready`, `doing`, `validated`, `integrated`).
This read-only tool changes no state.

Run `cardtask_list` right after `cardtask_decompose` to confirm the generated tasks.
Run it again to check which tasks are `validated` before you call `cardtask_integrate`.
It is the source of truth for internal card progress.

## cardtask-dispatch
`cardtask_dispatch id="CT-001"` requires the task in `ready`.
Any other status returns `"dispatch: task <id> is <status> — must be ready"`, wrapping `ErrInvalidTransition` (422).
Promote `draft -> ready` with `cardtask_move` first.

Dispatch resolves `repoRoot` from the workspace:
- A missing workspace returns 404 `"workspace \"<id>\" not found — cannot resolve repoRoot"`.
- A workspace without a directory returns 400 `"workspace \"<id>\" has no directory registered"`.

On success, dispatch creates an isolated git worktree and builds a minimal prompt with only the `TaskContract`.
It omits the full card description and sibling tasks.
It moves `ready -> doing`, sets `StartedAt` and `WorktreePath`, and returns `DispatchResult {task_id, worktree_path, prompt, allowed_tools}`.

## cardtask-move
`cardtask_move id="CT-001" to="<status>"` moves a task along the FSM.
- Empty `id` or `to` returns 400 `"id and to are required"`.
- A missing task returns 404.
- An invalid transition returns 422 `"invalid FSM transition: <from> → <to>"`.
- `to="doing"` sets `StartedAt`. `to="validated"` sets `ValidatedAt`.

Use `cardtask_move` mainly to promote `draft -> ready` before dispatch.
Normal flow tools (`dispatch`, `validate`, `integrate`) handle `doing`, `validated`, and `integrated`.
Use `cardtask_move` for manual fixes, including back edges (`ready -> draft`, `doing -> ready`, `validated -> doing`).

To discard a superseded or out-of-scope task, pass `to="discarded"` with a non-empty `reason`.
Discarding works only from `draft`, `ready`, or `doing`. Never discard a `validated` or `integrated` task.
The tool keeps discarded tasks visible in `cardtask_list` and `cardtask_get` with `status="discarded"`, `discarded_reason`, and `discarded_at`.
`cardtask_integrate` treats discarded tasks as resolved and does not block integration of remaining tasks.

## cardtask-integrate
`cardtask_integrate card_id="CD-100"` moves all `validated` tasks of a card to `integrated` together.
- Empty `card_id` returns 400 `"card_id is required"`.
- Any task not yet `validated` (or `discarded`) returns `ErrNotAllValidated` `"cardtask: not all tasks validated"` (HTTP 409).

On success, it returns `IntegrateResult {card_id, task_count, integrated_at}`.
Run it after all tasks pass validation to consolidate deliverables before advancing the card.

## cardtask-validate
`cardtask_validate` accepts `id`, `approved` (boolean), `report`, and `violated_criteria` (array).
Empty `id` returns 400 `"id is required"`.
The task must be in `doing`. Outside `doing`, it returns `"validate: task <id> is <status> — must be doing"`.
In the unmapped path, this string surfaces as HTTP 500 `"internal error"`.

- `approved=true` moves `doing -> validated` and sets `ValidatedAt`.
- `approved=false` keeps the task in `doing` and saves the divergence report for rework.

Validation checks each task against parent card acceptance criteria.
The tool returns `ValidateResult {task_id, approved, validation_report, validated_at}`.

## cardtask-full-flow
Follow these steps:
1. Run `cardtask_decompose card_id="CD-100"` to generate `<CardID>-T01...` in `draft`.
2. Run `cardtask_list card_id="CD-100"` to confirm the tasks.
3. Run `cardtask_move id="CD-100-T01" to="ready"` to enable dispatch.
4. Run `cardtask_dispatch id="CD-100-T01"` to create the worktree and prompt.
5. Complete the work inside the worktree.
6. Review the output and run `cardtask_validate id="CD-100-T01" approved=true`.
7. When every task is `validated`, run `cardtask_integrate card_id="CD-100"`.
8. Mark met ACs with `kanban_card-criteria-meet id="CD-100" index=N`.
9. Advance the card (`doing -> review -> tested -> done`).

## errors-cardtask
- `cardtask_dispatch` outside `ready`: 422 `"dispatch: task <id> is <status> — must be ready"`.
- `cardtask_validate` outside `doing`: 500 `"internal error"` (if `"validate: task <id> is <status> — must be doing"` is unmapped).
- `cardtask_integrate` with any task not `validated` and not `discarded`: 409 `"cardtask: not all tasks validated"`. Only `draft`, `ready`, and `doing` block it.
- `cardtask_decompose`: missing `card_id` returns 400, invalid `unit.type` returns 422, and missing `units` and ACs returns 500.
- `cardtask_move` invalid edge: 422 `"invalid FSM transition: <from> → <to>"`.
- `cardtask_create` returns 422 for `ErrEmptyUnit` (`"cardtask: unit name and type must not be empty"`), `ErrInvalidUnitType` (`"cardtask: unit type must be aggregate, class, or interface"`), and `ErrEmptyCardSummary` (`"cardtask: card_summary must not be empty"`).

## cardtask-synthesize
`cardtask.synthesize {card_id}` summarizes N task `ValidationReport` records into an `IntegrationBrief` via one local LLM call.
The brief contains `{card_id, task_count, summary, conflicts:[{task_id, reason}], ready_to_integrate}`.
With this RLM pattern, the orchestrator skips per-task `cardtask.list` plus `cardtask.get` reads before integration.

This read-only dry-run creates no FSM side effects.
It requires all tasks in `validated` or `integrated`; otherwise it returns `domain.ErrNotAllValidated` (409).

When you enable `WithSynthesis` (requires `OLLAMA_URL`), `cardtask.integrate` runs synthesis before fan-in.
It blocks with `ErrConflictsUnresolved` (409) only when `conflicts` is non-empty.
LLM outages or synthesis errors fail open and never block `cardtask.integrate`.
Without `synthesizeFor`, the route returns 501 and `cardtask.integrate` runs baseline `RF-17` behavior without a brief.
