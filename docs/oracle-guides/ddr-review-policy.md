---
title: "ddr - Reviewable Design Decision Records and Review Policy"
domain: tools
tags: [ddr, decision, review, policy, governance, kanban]
related_tools: [ddr.record, ddr.review, ddr.get, ddr.list, kanban.manage]
search_phrases:
  - how to record a design decision record with review policy in Ukar
  - how to approve activate reject or supersede a DDR
  - how forced overrides escalate to human review
  - why agent MCP tools cannot mutate review policy
---

## ddr

Use `ddr.*` tools to capture architectural and design decisions as reviewable units bound to a workspace and optional card.
- Use `sidetask-*` for operational tasks only (reindex, migration, cleanup).
- Use Parabok for competing hypotheses and Pareto frontiers; link the result through `evidence_ref`.
- Set `forced_override=true` when overriding a gate or Pareto recommendation.

## ddr-lifecycle

Each DDR follows one state machine:
- `proposed -> approved -> live -> superseded`
- `proposed | approved -> rejected`

Rules:
- Server stamps `author_id` and `reviewer_id` from verified credentials.
- An author cannot approve their own DDR (`403`).
- `human_required` DDRs reject non-human reviewers (`403`).
- Editing an `approved` or `live` DDR reverts it to `proposed` and clears prior review metadata.
- Activating a DDR verifies `content_hash == reviewed_content_hash` (`409` on mismatch).
- Cards with linked DDRs in `proposed`, `approved`, or tampered state cannot move to `review` or `done`.

## ddr-policy

Executable review policies live in PostgreSQL (`kanban_review_policies`).
- Default tiers:
  - `local` + `reversible` -> `auto` (activates immediately to `live`)
  - `module` + `reversible` -> `peer_agent`
  - `one_way_door`, `cross_domain`, or `infra` -> `human_required`
  - `forced_override=true` -> always `human_required` (cannot be downgraded)
- `POST /tools/ddr.policy-get` returns the policy JSON, `policy_hash`, and read-only `rendered_markdown`.
- `POST /tools/ddr.policy-set` requires admin authority and is intentionally omitted from agent MCP tools.

## ddr-example

```text
ddr.record workspace_id="my-ws" id="DDR-001" card_id="CD-10" title="Choose storage" decision="Use Postgres 16" reversibility="one_way_door" blast_radius="infra"
ddr.review workspace_id="my-ws" id="DDR-001" action="approve" note="Reviewed migration risk"
ddr.review workspace_id="my-ws" id="DDR-001" action="activate"
ddr.list workspace_id="my-ws" card_id="CD-10"
```

## ddr-projections

Terminal events project automatically:
- `live` creates Ontology node `DEC-DDR-<id>` (`NodeDecision`) and records a MANS `decision` segment.
- `superseded` links `RelSupersedes` from the replacement DDR node to the old DDR node.
- `rejected` records a MANS `failed_attempt` segment.
- Mutable review state never enters MANS.
