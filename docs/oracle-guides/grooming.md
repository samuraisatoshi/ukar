title: grooming and governance guide
namespace: oracle
tags: [grooming, governance, next-step, validate, backlog, ready, doing, scope-doc, criteria, gate, ollama]
domain: governance
search_phrases:
  - grooming validate card scope doc criteria kanban gate blocked
  - grooming backlog to doing oracle next-step IsGroomed ScopeDoc criteria
  - grooming-validate LLM complexity SDD TLA confidence gate advisory
  - grooming validate card too big shape limit split epic orders
  - grooming validate STE lint ASD-STE100 card text vault doc orders Portuguese passive voice
  - grooming validate doc check spec doc sections Problem Value Operation Boundaries Deliveries size code fence

## grooming
Grooming prepares a card for execution.
Define clear, testable acceptance criteria and document the intent with a scope doc or a rich description.
Under card policy v1 (`CD-GROOMING-GATE-SCOPE-OPTIONAL`, 2026-08-15), the check is `IsGroomed() = len(Criteria) >= 2 && (ScopeDoc != "" || len(Description) >= groomedDescriptionMinChars)`.
A card needs at least two criteria (`MinCriteria=2` in `card.go`).
It also needs a non-empty scope doc or a description of at least 280 characters (`groomedDescriptionMinChars` in `card.go`).

A scope doc is optional under v1 because a rich description records intent (`vault-ssot-policy`).
Below this bar, the card cannot move to `doing`.
The error is `ErrNotGroomed`:
`"kanban: card is not groomed (needs >= 2 criteria; enrich the card description (>= 280 chars) or attach a scope doc justified by the vault-ssot-policy)"`.
`kanban_next-step` tells you the exact action for each state.
`kanban_grooming-validate` runs the semantic LLM gate for complexity, acceptance criteria completeness, and formal spec needs.

## grooming-next-step
`kanban_next-step card_id="CD-100"` returns `Action {intent, to_status, description, blocked, tool, args, advisory, kb_hint}`.
An empty `card_id` returns HTTP 400 `"card_id is required"`.
A missing card returns HTTP 404.
Call `kanban_next-step` before you act, and repeat the act-and-check loop until you reach the target state.

The real intents are:
- `backlog` and `grooming-ungroomed`: `"groom"` (blocked until v1 has >= 2 criteria and either a scope doc or >= 280 description chars; `CD-GROOMING-GATE-SCOPE-OPTIONAL`).
- `grooming-groomed`: `"grooming-validate"` (tool `kanban.grooming-validate`).
- `ready`: `"implement"` or `"prepare"` (blocked with `"Cannot start: <error>"` if active-sprint or task gates fail).
- `doing`: `"review"`.
- `review`: `"verify"` (moves card to `tested`).
- `blocked`: `"unblock"`.
- `tested`: `"complete"` (blocked with `"All acceptance criteria must be met before done."` if any AC remains open).

Under card policy v2, the `groom` and `grooming-validate` steps also list the card shape limits (see `grooming-card-shape`).
Under v1, the text omits those rules.

## grooming-validate
`kanban_grooming-validate card_id="CD-100"` takes one parameter and runs the semantic gate.
An empty `card_id` returns HTTP 400 `"card_id is required"`.
Missing card reader or gate repo returns HTTP 503 `"grooming-validate: card reader and gate repo not configured"`.
A missing card returns HTTP 404 `"card not found: <error>"`.
Under card policy v2, the shape check runs first (see `grooming-card-shape`).
Under v1, no shape check runs.

Next comes the `EP-067` short-circuit: zero cardtasks returns HTTP 200 with `groomed=false`, `blocked=true`, and `suggested_tasks[0]="decompose_card_tasks"`.
SDD/TLA classification uses an LLM reasoner (`Ollama` when `OLLAMA_URL` has a value, otherwise `claude-cli`).
A classifier failure returns HTTP 503 `"sdd-tla classify: <error>"`.
`VerifyGrooming` is advisory and never blocks (`CD-775`).

The response fields are `card_id`, `groomed`, `sdd_tla_eval`, `complexity_profile`, `ac_completeness`, `signals`, `advisory`, `suggested_tasks`, `gate_created`, `confidence`, `verify_issues`, `blocked`, `antithesis` (`omitempty`), `shape`, `split_required`, and `orders` (v2 only, `omitempty`).
`blocked=true` happens when `TlaRequired`, `!SddComplete`, `!ac.Passed`, low `confidence`, blocked vault, or triggered `antithesis` occurs.
When `blocked=true`, the card cannot move to `ready`.

### Antithesis gate (`CD-GROOMING-ANTITHESIS-GATE`)
The adversarial pass (`AntithesisService`) cannot see `sdd_tla_eval`, `signals`, or the verdict.
It reads only the card title, description, and acceptance criteria.
It triggers when `signals.TlaRequired` or `complexity_profile.AnyMediumPlusDimension()` is true (medium+ in any dimension, lower than `sdd-tla`).

When it triggers, it creates the blocking grooming gate `"antithesis-reviewed"` regardless of `refuted=true` or `refuted=false`.
The requirement is the review itself, not the finding.
Transport or parse errors become advisory notes, but the tool still creates the gate.
The `antithesis` response field (`{refuted, findings, confidence}`) appears only when the gate triggers.

### Time budget (`CD-GROOMING-VALIDATE-WRITE-DEADLINE`)
The gate makes up to four sequential model calls: classification, adversarial review, confidence check, and hint generation.
With a slow reasoning model, the response can exceed 1 minute.
Ordinary requests keep a 1-minute server limit.
The `kanban_grooming-validate` route has its own 4-minute budget.

When the budget expires, the caller receives HTTP 504 naming the route and limit instead of a dropped connection.
Already saved decisions and gates stay saved.
The MCP proxy calls core without its own timeout, and Node's 5-minute default header timeout lets HTTP 504 arrive first.
The models still run sequentially, so a slow model stays slow.

## grooming-card-shape
The shape check is a rule of card policy v2.
A workspace on policy v1 runs no shape check and omits `shape`, `split_required`, and `orders` from its response.
A new workspace starts on v2.
An old workspace stays on v1.
The owner changes the policy with `workspace_update card_policy` (see `workspace-card-policy`).

The shape check runs first in `kanban_grooming-validate`, before any model call.
It counts characters in the description, characters in each criterion, criteria count, and active cardtasks.
Length counts characters, not bytes.
The limits are 1,000 characters for the description, 400 per criterion, 6 criteria, and 4 cardtasks.
A card holds a short description, a vault doc ref, and the criteria.
Put the spec in the vault doc.

Each limit over the cap adds one order in this sequence: description, each criterion in list order, criteria count, and cardtask count.
Long description: move the spec to a vault doc and link it.
Long criterion: shorten it and move details to the vault doc.
Too many criteria or cardtasks: split the card into an epic with one concern per card.

When over a limit, the tool answers at once with `blocked` true and `orders`.
`split_required` is true only for count orders.
No model runs, no gate saves, and nothing writes.

Within limits, the response includes the `shape` object with eight numeric fields: `description_chars`, `longest_criterion_chars`, `criteria`, `tasks`, `max_description_chars`, `max_criterion_chars`, `max_criteria`, and `max_tasks`.
`kanban_next-step` names the same limits in groom steps.
Under v2, card write tools enforce the same limits (see `card-write-guard` in guide `kanban-card`).
A card must also pass sufficiency to leave grooming (see `grooming-card-sufficiency`).

## grooming-card-sufficiency
The sufficiency check is a rule of card policy v2.
A workspace on policy v1 keeps `IsGroomed` with unchanged answers.
Under v2, a card leaves grooming only when sufficient.
It needs a title, a description of 40 characters or more, a vault doc ref ending in `.md`, and 2 criteria.
The 280-character description path in `grooming` and `grooming-flow-backlog-to-doing` does not apply to v2.
A long description never replaces the ref.

Each missing item adds one order in sequence: title, description, ref, criteria.
A description with plain-text acceptance criteria adds one more order.
Move each criterion to the criteria list with `kanban_card-criteria-add`.

`kanban_card-move` from `grooming` to `ready` returns HTTP 422 with the orders when the card fails sufficiency.
Entering `ready` from any other status skips this check.
`kanban_grooming-validate` appends the same orders after shape orders.
`kanban_next-step` returns a blocked groom step that names them.

The sufficiency check verifies only that the ref ends in `.md`.
The doc check reads the doc (see `grooming-doc-check`).
The write guard (`card-write-guard` in guide `kanban-card`) also blocks plain-text criteria in the description.

## grooming-ste-check
The STE check is a rule of card policy v2.
A workspace on policy v1 runs no STE check and returns unchanged answers.
Under v2, `kanban_grooming-validate` runs ASD-STE100 lint on the description, each criterion, and the card's vault doc.

A description sentence has 25 words at most.
A criterion sentence has 20 words at most.
A doc sentence follows the limit for its kind.
A paragraph has 6 sentences at most.

Each rule violation adds one order quoting the first 5 words of the sentence.
The rules check word count, Portuguese text, contractions, short forms, and paragraph length.
Each text gets 5 orders at most plus one count order.
Fix those first, then run the check again.

STE orders follow shape and sufficiency orders.
The tool answers at once with `blocked` true, no model call, and no write.
Passive voice creates an `advisory` note, never an order.
Card tools reject the same orders on write (see `card-write-ste` in guide `kanban-card`).

The check has limits.
It does not test the approved word list.
It detects Portuguese by accented letters and marker words.
One Portuguese accented letter (such as a-tilde or c-cedilla) triggers the order, even in a loan word.

It reads only refs ending in `.md`.
A missing doc triggers the doc check order and no STE order (see `grooming-doc-check`).
An unreadable doc adds an advisory note.
The check skips the title.

## grooming-doc-check
The doc check is a rule of card policy v2.
A workspace on policy v1 does not read the doc and returns unchanged answers.
Under v2, `kanban_grooming-validate` reads the card's vault doc once through the ref.
A spec doc has 6,000 characters at most across the whole file.
It has five sections: `Problem`, `Value`, `Operation`, `Boundaries`, and `Deliveries`.

The `Operation` section has 2 numbered steps at least.
The doc has no fenced code block.
A heading starts with 1 to 6 `#` characters and a space.
Section names match in any letter case.

Each failed rule adds one order in sequence: size, missing sections, Operation steps, code, and deliveries list (see `grooming-deliveries`).
A missing doc adds one order only: create it or fix the ref.
Each order has 20 words at most.
Doc orders follow sufficiency orders and precede STE orders.
The tool answers at once with `blocked` true, no model call, no gate, and no write.
A valid spec doc adds no order.

The check has limits.
It reads only refs ending in `.md`.
An unreadable doc adds an advisory note and no order.
It confirms each section exists, not that the section holds content.

## grooming-deliveries
The delivery rules apply under card policy v2.
A workspace on policy v1 ignores the list and returns unchanged answers.
The `Deliveries` section holds a numbered list.
Each item equals one delivery and one active cardtask.

The list holds 1 to 4 items.
An empty list adds one order.
More than 4 items add the epic order to split the card into an epic.

`cardtask_decompose` with no units creates one task per delivery in doc order (see guide `cardtask-decompose`).
Each task id has the format `<card>-T<NN>`.
The delivery text serves as the card summary and the task's only criterion.

`kanban_grooming-validate` compares active cardtasks with deliveries.
A task is active when its status is not `discarded`.
A task matches a delivery when its trimmed summary equals the delivery text (case-sensitive).
A delivery without a task adds: `"Delivery N has no cardtask: run cardtask_decompose."`
A task without a delivery adds: `"The cardtask <id> has no delivery in the doc: add the delivery or discard the task."`

These notes go into `advisory` after other notes.
They never block the card or change orders.
They need a found doc and a readable cardtask list.
The check does not judge delivery text.
An unreadable cardtask list adds no note.

## grooming-flow-backlog-to-doing
Follow this flow from `backlog` to `doing` under v1:

1. Run `kanban_card-move id="CD-100" to="grooming"`.
2. Optionally run `kanban_card-scope-doc id="CD-100" path="obsidian-vault/12-Scope-Docs/CD-100-title.md"`. Empty `id` or `path` returns HTTP 400 `"id and path are required"`. Under `CD-GROOMING-GATE-SCOPE-OPTIONAL`, you may skip this step if the description has >= 280 chars (`groomedDescriptionMinChars`).
3. Add at least two criteria with `kanban_card-criteria-add`.
4. Run `kanban_grooming-validate card_id="CD-100"` until `blocked=false`.
5. Run `kanban_card-move id="CD-100" to="ready"`.
6. Run `kanban_card-assign id="CD-100" agent="claude"`.
7. Run `kanban_card-assign-sprint id="CD-100" sprint_id="SP-XXX"` while the sprint is in `planning`.
8. Run `cardtask_decompose card_id="CD-100"` (`ErrNoCardTasks` requires >= 1 task).
9. Run `kanban_sprint-activate id="SP-XXX"`.
10. Run `kanban_card-move id="CD-100" to="doing"`.

Assign the sprint BEFORE you activate it.
An active sprint rejects `card-assign-sprint` with `ErrSprintFrozen`: `"kanban: sprint scope is frozen — use kanban.sprint-swap to exchange cards in an active sprint"`.

## grooming-criteria-add
`kanban_card-criteria-add id="CD-100" description="expected behavior X"` adds one acceptance criterion per call.
Empty `id` or `description` returns HTTP 400 `"id and description are required"`.
The minimum is mandatory: `IsGroomed` requires `len(Criteria) >= 2`.
`ac_completeness` in `kanban_grooming-validate` can also block with gate `ac-completeness` when criteria are vague or untestable.
Write observable, verifiable criteria that describe behavior instead of implementation.
CardTasks validate against these criteria before the card moves to `review`.

## grooming-criteria-meet
`kanban_card-criteria-meet id="CD-100" index=0` marks the zero-based acceptance criterion as met.
An empty `id` returns HTTP 400 `"id is required"`.
Moving to `review` requires at least one met AC (`ErrNoACsMet`: `"kanban: at least one acceptance criterion must be met before review"`).
Cards with zero criteria skip the `review` check.

Moving to `done` requires all ACs met (`ErrCriteriaNotMet`: `"kanban: all acceptance criteria must be met before done"`).
`AllCriteriaMet` is `false` when a card has zero criteria.
Mark an AC met only with real proof, typically after `cardtask_validate` and `cardtask_integrate`.

## errors-grooming
- `kanban_grooming-validate` returns HTTP 503 when card reader or gate repo is missing (`"grooming-validate: card reader and gate repo not configured"`).
- It returns HTTP 503 when the LLM classifier fails (`"sdd-tla classify: <error>"`).
- It returns HTTP 404 `"card not found: <error>"` for a missing card.
- `blocked=true` saves gates `ac-completeness`, `sdd-tla`, `grooming-confidence`, or `vault-similarity` and blocks moving to `ready`.
- Moving to `doing` without a grooming bar returns HTTP 422 `ErrNotGroomed`. That requires >= 2 criteria and either a scope doc or >= 280 description chars. Literal error: `"kanban: card is not groomed (needs >= 2 criteria; enrich the card description (>= 280 chars) or attach a scope doc justified by the vault-ssot-policy)"`.
- Moving to `doing` without a sprint returns HTTP 422 `ErrNoSprint`.
- Moving to `doing` without an agent returns HTTP 422 `ErrNoAgent`.
- Moving to `doing` without tasks returns HTTP 422 `ErrNoCardTasks`.
- Moving to `review` without a met AC returns HTTP 422 `ErrNoACsMet`.
- Assigning an active sprint returns HTTP 422 `ErrSprintFrozen`.
- Gate `sdd-tla` records `"TLA+/TLC required (deterministic L0): invariants × non-deterministic state space"`.
- Exceeding the 4-minute route budget returns HTTP 504 naming the route and limit. Saved work stays saved. Do not treat HTTP 504 as a missing card or retry in a loop. Check card gates first before you retry.
