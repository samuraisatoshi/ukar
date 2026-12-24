---
title: "kanban-card - create, read, update, and delete cards"
domain: governance
tags: [kanban, card, create, assign, update, criteria, field, dependency]
related_tools: [kanban_card-create, kanban_card-get, kanban_card-list, kanban_card-update, kanban_card-close, kanban_card-delete, kanban_card-move, kanban_card-assign, kanban_card-assign-epic, kanban_card-assign-sprint, kanban_card-blocked-by, kanban_card-unblock, kanban_card-depends-on, kanban_card-depends-on-remove, kanban_card-brief, kanban_card-field-get, kanban_card-field-set, kanban_card-criteria-add, kanban_card-criteria-meet, kanban_card-scope-doc, kanban_card-git-state, kanban_card-array-op, kanban_card-transpile]
search_phrases:
  - how to create a card in kanban
  - how to assign a card to a sprint and epic
  - how to add acceptance criteria to a card
  - how to mark an acceptance criterion as met
  - how to link a scope doc to a card
  - how to read custom fields on a card
  - how to block a card with a dependency
  - why a card returned 422 for text over the limit
  - why a card returned 422 from the ASD-STE100 text lint
---

## kanban-card-overview

`kanban_card-create` creates a card in the specified workspace. It requires `id`, `workspace_id`, and `title`.
It accepts optional `description`, `criteria` (string array), and `priority` (`low|medium|high|critical`).
A new card starts in `backlog` status. Do not reuse an existing card ID (returns HTTP 409).
Use `kanban_card-get id="CD-XXX"` to read the full state: status, criteria, sprint, agent, epic, and `scope_doc`.
Use `kanban_card-list` to list board cards with optional status, sprint, or epic filters.

## kanban-card-parameters

- `kanban_card-assign id="CD-XXX" agent="claude"`: assigns an executing agent.
- `kanban_card-assign-sprint id="CD-XXX" sprint_id="SP-YYY"`: links the card to a sprint. Returns `alignment_score` and warns on low score without blocking.
- `kanban_card-assign-epic id="CD-XXX" epic_id="EP-ZZZ"`: links the card to an epic.
- `kanban_card-update id="CD-XXX" description="..." notes="..."`: updates text fields.
- `kanban_card-criteria-add id="CD-XXX" criterion="AC text"`: adds one acceptance criterion.
- `kanban_card-criteria-meet id="CD-XXX" index=0`: sets `AC[0]` as `met=true` (0-based index).
- `kanban_card-field-get id="CD-XXX" field="key"` and `kanban_card-field-set id="CD-XXX" field="key" value="val"`: reads and writes free custom fields.
- `kanban_card-scope-doc id="CD-XXX" path="12-Scope-Docs/CD-XXX-title.md"`: links a scope doc to the card.
- `kanban_card-brief id="CD-XXX"`: returns a compact summary with title, status, criteria, sprint, and agent.

## kanban-card-example

```
# Create a card
kanban_card-create id="CD-200" workspace_id="UKAR"
  title="Implement feature X" priority="high"
  criteria=["Feature X works for valid input", "Returns HTTP 422 for invalid input"]

# Assign and link
kanban_card-assign id="CD-200" agent="claude"
kanban_card-assign-sprint id="CD-200" sprint_id="SP-050"
kanban_card-assign-epic id="CD-200" epic_id="EP-010"
kanban_card-scope-doc id="CD-200" path="12-Scope-Docs/CD-200-feature-x.md"

# Mark AC[0] as met
kanban_card-criteria-meet id="CD-200" index=0

# Inspect
kanban_card-get id="CD-200"
kanban_card-brief id="CD-200"
```

## kanban-card-errors

- Duplicate `id`: returns 409.
- Absent `workspace_id`: returns 422 `workspace_id is required`.
- Invalid `priority`: returns 422 `invalid priority` (valid values: `low`, `medium`, `high`, `critical`).
- `kanban_card-criteria-meet` with an out-of-range index: returns 422.
- `kanban_card-assign-sprint` with an unknown sprint: returns 404.
- `kanban_card-scope-doc` without `path`: returns 422 `InputValidationError`.
- `kanban_card-get` with an unknown ID: returns 404.
- `kanban_card-depends-on` and `kanban_card-blocked-by` accept `blocker_id`. An unknown card returns 404.
- `kanban_card-depends-on-remove id="CD-XXX" depends_on="CD-YYY"` deletes one `depends_on` link. It is idempotent and does not fail on an absent link.
- Unlike `card-depends-on`, `card-depends-on-remove` skips same-workspace checks and `checkNoCycle`. Deleting an edge never creates a cycle. Use it to delete legacy cross-workspace `depends_on` links (before CD-617).
- Under card policy `v2`, five write tools reject over-limit text with HTTP 422 and instructions (see `card-write-guard`).

## kanban-card-antipatterns

- Do not record design decisions with `kanban_card-update`. Use `workspace_kb-add` because RAG does not index card fields.
- Do not reuse existing card IDs.
- Do not leave out `workspace_id` when you create a card.
- Do not mark criteria as met before you verify the work. The `review -> done` gate requires all criteria met.
- Do not link a scope doc with a vault-relative path mistake. Start from the vault root (for example, `12-Scope-Docs/CD-XXX.md`).
- Do not confuse `kanban_card-blocked-by` (a dependency on another card) with `blocked` status. They are different fields.

## kanban-card-delete

`kanban_card-delete id="CD-XXX"` deletes a card permanently from the board.
You cannot undo this action. Use it only for duplicates or cards that you create by mistake.
Do not use it to close finished work. Use `kanban_card-close` instead.
A card with active cardtask items returns 409 `"card has active tasks"`.
If a card is in `doing`, move it to `backlog` before you delete it to keep context.
The tool returns `true` on success and 404 when the card does not exist.

## card-writing-rule

A card follows the Writing rule section of `ukar://agents`. The title is one sentence with the conclusion first.
The description states the problem, value, and boundaries in short sentences.
Each criterion is one sentence that a test or measurement can prove.

## card-write-guard

Under card policy `v2`, five card tools reject text over a length limit. The tools are `kanban_card-create`, `kanban_card-update`, `kanban_card-criteria-add`, `kanban_card-field-set`, and `kanban_card-array-op` with op `add`.
The limits are 1,000 characters for the description, 400 characters for one criterion, and 6 criteria total.
Each character counts as one Unicode code point, matching `kanban_grooming-validate`.
On failure, the tool returns HTTP 422 with one instruction for each broken limit.
The tool stores nothing. A multi-field `kanban_card-update` stores no changes from that call.
The guard checks only the text that the call writes.
An existing card over the limit does not block moves, title changes, or identical text retries.
Writing new over-limit text or a 7th criterion fails with HTTP 422.
The tools also reject a description that contains acceptance criteria as plain text.
Under `v2`, `kanban_card-move` rejects a card that fails grooming sufficiency checks with HTTP 422 (see `grooming-card-sufficiency` in the grooming guide).
Under card policy `v1`, the tools accept any text as before.
The owner sets the policy with `workspace_update card_policy` (see `workspace-card-policy`).
Two concurrent calls can exceed 6 criteria. `kanban_grooming-validate` detects that condition.

## card-write-ste

Under card policy `v2`, the same five tools run the ASD-STE100 lint on text that the call writes.
Each rule violation adds one instruction in the HTTP 422 response after the length instructions.
See the Writing rule section of `ukar://agents` for sentence limits.
The lint flags long sentences, Portuguese text, contractions, short forms, and paragraphs with more than 6 sentences.
The instructions match the text in `kanban_grooming-validate`.
The lint checks only the text that the call writes.
It checks new or changed criteria. It treats a copy of an old criterion as new text.
Moves, title changes, and identical text retries pass. A rejected call stores nothing.
Passive voice never blocks a write. The check does not enforce the approved word list.
One Portuguese accented letter triggers the Portuguese order, including inside a loan word.
Under card policy `v1`, the tools accept any text in any language (see `grooming-ste-check` in the grooming guide).
