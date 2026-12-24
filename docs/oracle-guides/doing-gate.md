title: doing gate guide
namespace: oracle
tags: [doing, gate, cardtask, ready, HasTasksAdapter, ErrNoCardTasks, doing-gate]
domain: governance
search_phrases:
  - doing gate cardtask required before moving card to doing ErrNoCardTasks
  - kanban ready to doing gate 422 cardtask decompose bypass force
  - HasTasksAdapter CardTaskCheckerPort doing gate diagnosis next-step

## doing-gate
The doing gate blocks `ready -> doing` transitions when a card has zero cardtasks. `doing_gate.go` enforces it through `CardTaskCheckerPort`. A nil port or adapter error skips the gate for backward compatibility. Failure returns `ErrNoCardTasks` (HTTP 422).

## ready-to-doing
Follow this sequence before moving a card to `doing`:
1. Run `kanban.cardtask-decompose card_id="CD-100"`, or run `cardtask.create` for a manual task.
2. Run `kanban.card-assign id="CD-100" agent="claude"`.
3. Run `kanban.card-assign-sprint id="CD-100" sprint_id="SP-XXX"`.
4. Run `kanban.card-move id="CD-100" to="doing"`.
If step 4 returns HTTP 422 with `ErrNoCardTasks`, run step 1 and retry.

## bypass-doing-gate
`kanban.card-move id="CD-100" to="doing" force=true reason="mandatory justification"`
Use bypass only for infra or config cards that need no decomposition. `slog.WarnContext` audits every bypass.

## has-tasks-adapter
`HasTasksAdapter` in `infra/kanban/has_tasks_adapter.go` implements `CardTaskCheckerPort`. It queries `PgCardTaskRepository.ListByCard`; `len > 0` passes the gate. A nil port leaves the gate inactive. A DB error skips the gate (non-blocking by design).

## diagnose-doing-gate
- `kanban.next-step card_id="CD-100"` shows the missing precondition explicitly.
- `kanban.cardtask-list card_id="CD-100"` lists tasks. If empty, run `cardtask.decompose`.

## errors-doing-gate
- `ready -> doing` with zero tasks returns HTTP 422 `ErrNoCardTasks`.
- Nil port (missing adapter) leaves the gate inactive and allows transition.
- Adapter DB error skips the gate (non-blocking by design).
