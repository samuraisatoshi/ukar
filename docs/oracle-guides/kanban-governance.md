---
title: "kanban-governance - governance oracle and workflow checks"
domain: governance
tags: [kanban, governance, next-step, grooming, auto-groom, fast-track, policies]
related_tools: [kanban_next-step, kanban_governance-validate, kanban_governance-policies, kanban_grooming-validate, kanban_auto-groom, kanban_fast-track]
search_phrases:
  - what is the next step for a kanban card
  - how to validate card grooming before moving to ready
  - how to fast-track an urgent card
  - how to auto-groom cards in backlog
  - what are the workspace governance policies
  - how to check card compliance with board rules
---

## kanban-governance-overview

`kanban_next-step card_id="CD-XXX"` is the central entry point for governance.
It returns `{Intent, ToStatus, Description, Blocked, tool, args}` with the exact action for the current card state.
Call it before any status move to follow the FSM and workspace policies.

`kanban_governance-validate card_id="CD-XXX"` checks a card against all active policies and returns violations.
`kanban_governance-policies` lists active workspace policies: WIP limits, minimum acceptance criteria, and required gates.

`kanban_grooming-validate card_id="CD-XXX"` checks if a card can move to `ready`.
It checks AC completeness, scope doc, and SDD/TLA requirements, and suggests task decomposition.
It returns `{groomed, confidence, signals, suggested_tasks, antithesis?}`.
When `eval.ComplexityProfile.AnyMediumPlusDimension() || signals.TlaRequired` is true, it triggers two conditional gates:

- `antithesis-reviewed`: runs a blind adversarial LLM second opinion on the card. It exposes the verdict in the `antithesis` response field.
- `grill-me-reviewed` (`CD-GRILL-ME-GATE`, 2026-09-05): requires structured human elicitation before `ready`. It uses the same trigger and checks human evidence during `kanban_gate-pass`, with no extra LLM call.

The elicitation protocol lives in `.ukar/commands/grill-me.md` (`CD-GRILL-ME-HOST-NEUTRAL-DISTRIBUTION`, 2026-09-11).
Any LLM agent on any host can run this plain-text interview with no special MCP tool.
`/grill-me-ukar` is only a Claude Code slash command that points to that file.
On other hosts (such as OpenCode), read `.ukar/commands/grill-me.md` with `file_read` and follow the protocol manually.

`kanban_auto-groom` finds backlog cards without acceptance criteria and moves them to grooming via LLM (Ollama or `claude-cli`).
It accepts optional `elicited_decisions` (`CD-GRILL-ME-TO-SPEC-HANDOFF`, 2026-09-04), such as a grill-me decision log.
When present, the model formalizes those decisions instead of inventing alternatives for covered topics.

`kanban_fast-track card_id="CD-XXX"` creates a minimal sprint and moves a card through the cycle without full grooming.
Use it only for critical hotfixes.

## kanban-governance-parameters

- `kanban_next-step card_id="CD-XXX"`: takes `card_id` only. Returns `Blocked:true` when a precondition blocks the move.
- `kanban_grooming-validate card_id="CD-XXX"`: takes `card_id` only. Returns `groomed:bool`, `confidence:float` (`0.0`-`1.0`), `blocked:bool`, `suggested_tasks[]`, and optional `antithesis:{refuted,findings,confidence}?`.
- `kanban_fast-track card_id="CD-XXX"`: creates a fast-track sprint automatically. Do not use it on cards already in `doing`. It skips `antithesis-reviewed` and `grill-me-reviewed` because it skips `kanban_grooming-validate`.
- `kanban_governance-policies`: takes no parameters. Returns policies with thresholds and status.
- `kanban_auto-groom`: requires `title`. Accepts optional `description`, `epic_context`, `ollama_model`, and `elicited_decisions`. When called without a card, it processes all eligible cards in the active workspace.

## kanban-governance-example

```
# Workflow guided by the governance oracle
kanban_next-step card_id="CD-200"
# Response: {Intent:"groom", ToStatus:"grooming", Description:"Move to grooming..."}

kanban_card-move id="CD-200" to="grooming"
kanban_grooming-validate card_id="CD-200"
# If groomed:true, move to ready

# Fast-track for an urgent hotfix
kanban_fast-track card_id="CD-200"

# Check active policies
kanban_governance-policies
```

## kanban-governance-errors

- `kanban_next-step` with an unknown card: returns 404.
- `kanban_grooming-validate` returns `blocked:true` with `suggested_tasks` when tasks need decomposition.
- `groomed:true` with `confidence < 0.8` shows partial validation. Review `advisory[]`.
- `kanban_fast-track` on an active card: returns 422 `ErrInvalidTransition`.
- `kanban_governance-validate` returns violations only and does not block by itself. It is an audit tool.
- Pending `grill-me-reviewed` or `antithesis-reviewed` gates block `ready` until `kanban_gate-pass` receives non-empty evidence. `auditGroomingOverride` checks this for every `phase=grooming` gate.
- For `grill-me-reviewed`, paste the decision log from `.ukar/commands/grill-me.md` (via `/grill-me-ukar` or direct file read), or write an explicit `"not applicable"` justification.
- If your workspace cannot read `.ukar/commands/grill-me.md`, run `rag_oracle-search` for `"grill-me"` to load the protocol. Do not invent the interview or skip directly to `"not applicable"`.

## kanban-governance-antipatterns

- Do not move a card without calling `kanban_next-step` first. The oracle detects preconditions that the model can miss.
- Do not ignore `groomed:false` or `confidence < 0.8`. They show structural gaps in the card.
- Do not use `kanban_fast-track` for non-critical work. Reserve it for critical hotfixes.
- Do not confuse `kanban_grooming-validate` (evaluates one card) with `kanban_governance-validate` (checks board policies).
