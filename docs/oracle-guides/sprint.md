title: sprint domain guide
namespace: oracle
tags: [sprint, create, activate, close, swap, update, conflict-detect, replan, list, freeze, goal, velocity, fsm]
domain: governance
search_phrases:
  - sprint create activate close swap replan FSM planning active closed
  - sprint scope frozen ErrSprintFrozen assign card sprint-swap kanban
  - sprint velocity goal conflict-detect replan carry-forward list backlog

## sprint

A sprint is the iterative work container in kanban. Its FSM runs `planning -> active -> closed`, with `cancel` allowed from `planning` or `active`.

An active sprint has a frozen scope. Calling `kanban_card-assign-sprint` directly returns 422 `ErrSprintFrozen`: `"kanban: sprint scope is frozen — use kanban.sprint-swap to exchange cards in an active sprint"`. Exchange cards in an active sprint only with `kanban_sprint-swap`.

Assign all cards while the sprint stays in `planning`. Then activate the sprint. Invalid FSM transitions return 422 `ErrInvalidTransition`.

## sprint-create

`kanban_sprint-create` accepts `id`, `name`, `goal`, `velocity_planned` (int), and `workspace_id`.

Validation rules:

- Empty `id` or `name` returns 400 `"id and name are required"`.
- Empty `goal` returns 400 `"goal is required: sprint must have a value delivery goal"`. `goal` is mandatory.
- Unresolved workspace returns 400 (missing required `workspace_id`).
- Negative `velocity_planned` triggers unmapped `ErrInvalidVelocity` (`"kanban: velocity must not be negative"`), which returns 500 `"internal error"`.

Example: `kanban_sprint-create id="SP-050" name="SP-050 — feature X" goal="deliver feature X to users" velocity_planned=5`. Response: `{"id": "SP-050"}`.

## sprint-assign-and-activate

Always assign cards before you activate the sprint:

1. Run `kanban_sprint-create id="SP-050" name="..." goal="..."`.
2. Repeat `kanban_card-assign-sprint id="CD-XXX" sprint_id="SP-050"` for each card while in `planning`. Empty `id` or `sprint_id` returns 400 `"id and sprint_id are required"`.
3. Run `kanban_sprint-activate id="SP-050"`.
4. Run `kanban_card-move id="CD-XXX" to="doing"`.

Activation requires status `planning` (otherwise 422 `ErrInvalidTransition`). It also requires a non-empty `goal` (otherwise 422 `ErrSprintGoalRequired`: `"kanban: sprint must have a value delivery goal before activation"`). After activation, scope freezes and changes require `kanban_sprint-swap`.

`kanban_card-assign-sprint` returns `alignment_warning` (`"Card may not align with sprint goal: <goal>"`) when title and description similarity to `goal` is low.

## sprint-close

`kanban_sprint-close id="SP-050"` requires status `active` (otherwise 422 `ErrInvalidTransition`). Empty `id` returns 400 `"id is required"`.

The tool sets status to `closed`, records `ClosedAt`, and sets `VelocityActual` to the count of `done` cards.

The response can include `performance`, `kb_summary`, `community_summary_draft`, and `escalation_candidates`. For `CD-KB-ORACLE-AUTOESCALATE`, `escalation_candidates` counts KB entries that wait for escalation. These entries pass the oracle gate (`confidence>=0.80`, `success_count>=2`, `published`, no `needs_review`). Zero or omitted means zero entries qualify. The scan always runs.

When `escalation_candidates > 0`, the tool queues a human question with `qa_ask` suggesting `workspace.kb-oracle-escalate`. `sprint-close` never escalates on its own.

To continue work, create a new sprint and assign remaining cards. To preserve unfinished cards as carry-forward, use `kanban_sprint-replan`.

## sprint-swap

Exchange cards in an active sprint with `kanban_sprint-swap sprint_id="SP-050" remove_card_id="CD-OLD" add_card_id="CD-NEW" reason="reason"`.

- Any empty ID among the three returns 400 `"sprint_id, remove_card_id and add_card_id are required"`.
- A non-active sprint returns 422 `ErrInvalidTransition`.
- Freeze guard: you cannot unassign a card in `doing` or `review` (returns 422 `ErrInvalidTransition`). Unassign only cards in `backlog`, `ready`, `tested`, or `blocked`.
- Unassigning a card not in the sprint returns unmapped `"kanban: card <id> is not assigned to sprint <id>"` (500).
- The tool assigns `add_card_id` past the freeze guard and writes a `swap_note` on the card from `remove_card_id`.

## sprint-update

`kanban_sprint-update` accepts `id` and optional patch fields `name`, `goal`, and `velocity_planned` (pointers; it overwrites only provided fields).

- Empty `id` returns 400 `"id is required"`.
- `planning` and `active` sprints accept updates. `closed` or `cancelled` sprints return 422 `ErrInvalidTransition`.
- Empty `name` returns 422 `ErrEmptyName`.
- Negative `velocity_planned` triggers unmapped `ErrInvalidVelocity` (500).

Example: `kanban_sprint-update id="SP-050" goal="new goal" velocity_planned=8`.

## sprint-conflict-detect

`kanban_sprint-conflict-detect sprint_id="SP-050" new_demand="description of the new demand"` reads the sprint goal and uses LLM inference. It returns `conflict_level` (`none`, `minor`, `major`), `reason`, and actionable `options`.

- Empty `sprint_id` or `new_demand` returns 400 `"sprint_id and new_demand are required"`.
- Unknown sprint returns 404 `"sprint not found: <error>"`.
- LLM failure returns 503 `"conflict-detect: <error>"`.

Use this tool when new demand may shift the sprint goal. `none` or `minor` suggests accommodation. `major` recommends replanning.

## sprint-replan

Use `kanban_sprint-replan id="SP-050"` when `sprint-conflict-detect` returns `conflict_level=major`.

- Empty `id` returns 400 `"id is required"`.
- Non-active sprint returns 422 `ErrInvalidTransition`.

The tool closes the sprint early, records actual velocity, and returns `ReplanResult {closed_sprint_id, carry_forward}`. `carry_forward` lists card IDs not in `done`.

Next, run `kanban_sprint-create` with a new goal. Assign the `carry_forward` cards while the new sprint stays in `planning`. Then activate it.

## sprint-list

- `kanban_sprint-list` takes no parameters and returns sprint summaries `{id, name, status, velocity_planned, velocity_actual}`.
- `kanban_sprint-get id="SP-050"` returns details for one sprint (empty `id` returns 400; missing sprint returns 404).
- `kanban_sprint-backlog id="SP-050"` lists all cards in the sprint regardless of status.

Use `sprint-list` to find the active sprint before you assign cards. Use `sprint-backlog` to inspect current scope during execution.
