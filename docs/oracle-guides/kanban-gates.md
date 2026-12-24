---
title: "kanban-gates - quality gates in the card lifecycle"
domain: governance
tags: [kanban, gate, pass, fail, skip, run, list]
related_tools: [kanban_gate-run, kanban_gate-pass, kanban_gate-fail, kanban_gate-skip, kanban_gate-list]
search_phrases:
  - how to run a quality gate on a card
  - how to mark a gate as passed or failed
  - how to list pending gates on a card
  - how to skip a gate with a reason
  - what gates do in the kanban lifecycle
---

## kanban-gates-overview

Gates are quality checkpoints attached to card status transitions (for example, `doing -> review` and `review -> tested`).

- `kanban_gate-list card_id="CD-XXX"` lists all gates on a card with status (`open`, `passed`, `failed`, or `skipped`).
- `kanban_gate-run card_id="CD-XXX" gate="<name>"` runs programmatic checks for a gate automatically.
- `kanban_gate-pass card_id="CD-XXX" gate="<name>"` sets a gate to `passed` manually.
- `kanban_gate-fail card_id="CD-XXX" gate="<name>" reason="<reason>"` marks a gate as `failed` with a required reason.
- `kanban_gate-skip card_id="CD-XXX" gate="<name>" reason="<reason>"` skips a gate with a required reason. Use it only when a gate does not apply (for example, docs cards with no code changes).

Unmet gates block the status transition with `ErrGateNotMet` (HTTP 422).

## kanban-gates-parameters

- `kanban_gate-list card_id="CD-XXX"`: returns all gates on the card. Takes no extra filters.
- `kanban_gate-run card_id="CD-XXX" gate="<name>"`: requires `card_id` and `gate`.
- `kanban_gate-pass card_id="CD-XXX" gate="<name>"`: requires no `reason`.
- `kanban_gate-fail card_id="CD-XXX" gate="<name>" reason="<reason>"`: requires `reason`.
- `kanban_gate-skip card_id="CD-XXX" gate="<name>" reason="<reason>"`: requires `reason`. Without `reason`, returns HTTP 422.
- Common gates: `domainmap`, `rag-index`, `vault-doc`, `build`, `test`.

## kanban-gates-example

```
# List gates for a card
kanban_gate-list card_id="CD-200"
# Returns: [{gate:"domainmap", status:"open"}, {gate:"build", status:"passed"}]

# Run a gate automatically
kanban_gate-run card_id="CD-200" gate="domainmap"

# Pass a gate manually
kanban_gate-pass card_id="CD-200" gate="domainmap"

# Fail a gate with a reason
kanban_gate-fail card_id="CD-200" gate="build" reason="compilation error in pkg/foo"

# Skip a gate with a reason
kanban_gate-skip card_id="CD-200" gate="domainmap" reason="docs card - no code changes"
```

## kanban-gates-errors

- `kanban_gate-fail` without `reason`: returns 422.
- `kanban_gate-skip` without `reason`: returns 422.
- Unknown gate on the card: returns 404.
- Unknown card: returns 404.
- Gate already in a terminal state (`passed`, `failed`, or `skipped`): returns 422 `ErrInvalidTransition`.
- `ErrGateNotMet`: returns 422 when you move a card with a required `open` gate.
- `ErrReviewGateStale`: returns unmapped 500 on review moves without updated domainmap, RAG, and vault. Pass `force=true reason="..."` to bypass it.

## kanban-gates-antipatterns

- Do not skip gates without an explicit `reason`.
- Do not use `kanban_gate-skip` as a shortcut to avoid required work. Gates protect quality.
- Do not confuse `kanban_gate-*` (card gates) with `kanban_kanban-gates` (a separate ICG entity).
- Do not ignore `ErrGateNotMet`. Resolve the blocking gate before you move the card.
- For docs or guide cards with no code changes, use `kanban_gate-skip` with a clear `reason`.
