title: antagonist gate guide (agent digest)
domain: governance
related_tools: [cardtask_move]
tags: [antagonist, gate, cardtask-move, review, escalation, trace, qa_ask, sessionqa, workspace-kb-add, haiku]
search_phrases:
  - antagonist gate cardtask move to review blocked refuted indeterminate
  - antagonist-reviewed post production challenge postconditions artifact
  - antagonist escalation qa_ask sessionqa trace workspace kb-add searchable

## antagonist-gate

The antagonist gate blocks `cardtask_move(to="review")` when the post-production antagonist refutes the cardtask `postconditions` against the actual artifact. The antagonist uses a pinned Haiku model (`internal/app/kanban/antagonist_service.go`).

`checkAntagonistGate` (`scripts/lib/ukar-kanban-gate.js`) runs inside the `PreToolUse` hook alongside `checkReviewGate`. Both run on the same transition. Either gate can block the move.

Each attempt calls `POST /tools/kanban.antagonist-challenge` and computes `git diff HEAD` live. There is no stored gate or content hash, so no stale pass can occur. It blocks phase transitions only.

## antagonist-gate-outcomes

Each call returns one of three outcomes:

- `refuted`: finds a real contradiction with plausible harm between premise and artifact. Blocks with `findings` and `confidence`.
- `not_refuted`: finds no issue. Opens the gate automatically; the verdict acts as evidence.
- `indeterminate`: model failed, output broke schema, or input contract lacked fields. Blocks like `refuted`. It never passes on judgment failure.

`fail_open` occurs only when nothing can run a challenge: Ukar unreachable, cardtask lacks authored `postconditions`, or no uncommitted diff exists.

## antagonist-gate-escalation-trace

When the outcome is `refuted` or `indeterminate`, the gate escalates via `qa_ask`. It sets `channel="antagonist-gate"`, `slug=taskId`, and `target_agent=card.agent`. This reuses the existing `qa` session without a parallel channel. Query it with `qa_status` or `qa_list` on `antagonist-gate`.

The gate saves every outcome (including `not_refuted`) via `workspace.kb-add` with tags `[taskId, cardId, "antagonist-trace"]`. Query traces with `workspace_kb-search`.

Both `qa_ask` and `workspace.kb-add` are best-effort. Failures there never change the allow or block decision from the antagonist verdict.

## diagnose-antagonist-gate

To find why a cardtask hit a block, search the trace with `workspace_kb-search query="<taskId>"` (tag `antagonist-trace`). You can also read the raw verdict with `qa_status channel="antagonist-gate" entry_id="<taskId>"`.

`kanban.next-step card_id="CD-100"` does not list this block. Read the failed `cardtask_move` stderr instead.

## antagonist-gate-example

```
# Attempt to move to review - blocked by refutation
cardtask_move id="CD-100-T01" to="review"
# stderr: [kanban.antagonist-gate] The post-production antagonist refuted the premise of cardtask CD-100-T01.

# Query the trace after the fact
workspace_kb-search workspace_id="WORKSPACE_ID" query="CD-100-T01"

# Query the escalation
qa_status channel="antagonist-gate" entry_id="CD-100-T01"
```

## errors-antagonist-gate

A persistent block without clear `findings` usually means `indeterminate` (Haiku failure, invalid schema, or incomplete contract) rather than `refuted`. Check `indeterminate_kind` in stderr to distinguish them.

An unexpected block on a cardtask without real code changes usually means vague or missing `postconditions` in `TaskContract`. The antagonist cannot evaluate them usefully.

Run `cardtask_move` again after changing code or `postconditions`. That triggers a new antagonist call and replaces the prior result.
