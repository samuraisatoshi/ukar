---
description: Runs the card start workflow guided by the governance oracle (kanban_next-step)
---
Run the card start workflow for card $ARGUMENTS.

If $ARGUMENTS is empty, run `kanban-board-view`. Ask the user which card to start.

Otherwise:

1. Run `governance-next-step card_id="$ARGUMENTS"` to get the recommended next action.
2. Follow the oracle response. It tells you the exact tool and arguments to call next.
3. After each step, call `governance-next-step` again to get the next action.
4. Repeat until the card reaches **doing** status.
5. Auto-bind the workspace (`CD-124`). Call `kanban-card-get card_id="$ARGUMENTS"` and inspect `targetWorkspaceId`:
   - If `targetWorkspaceId` is present, call `workspace-set-context workspace_id="<targetWorkspaceId>"`. Include this line in your output: `Auto-bind: component workspace set to <targetWorkspaceId>`.
   - If `targetWorkspaceId` is absent, skip this step silently with no error.
6. Start a context session: `context-session-start purpose="$ARGUMENTS: <card title>"`.
7. Report the card brief with `kanban-card-brief card_id="$ARGUMENTS"`.

The governance oracle handles all status-specific logic. This includes grooming checks, sprint and agent assignment, and scope doc creation. Trust its prescriptive output instead of hardcoding the workflow. Scope doc creation is conditional under `vault-ssot-policy` (`rag_oracle-search query="vault ssot policy" domain="governance"`). The canonical guide is at `docs/oracle-guides/vault-ssot-policy.md`. Create a scope doc only when the card carries narrative content beyond its `description`. Examples include architectural decisions, risks, or multi-package design. Do not create a doc for a trivial or medium card with a complete description and at least two criteria.

## Manual fallback (if oracle unavailable)

If `governance-next-step` is unavailable, run this sequence:

1. Call `kanban-card-get card_id="$ARGUMENTS"` to check the current state.
2. Take action based on status:
   - **backlog**: move to `grooming`, add ACs, validate grooming, and move to `ready`.
   - Create a scope doc (`scope-docs/<CD-ID>-scope.md`; taxonomy in migration under `CD-VAULT-TAXONOMY-MIGRATION`) only for extra narrative content.
   - Extra content includes architectural decisions, risks, or multi-package design.
   - Read the policy with `rag_oracle-search query="vault ssot policy" domain="governance"` (`docs/oracle-guides/vault-ssot-policy.md`).
   - Do not create a doc for a trivial or medium card with a complete description and at least two ACs.
   - **grooming**: run `kanban-grooming-validate`, complete missing items, and move to `ready`.
   - **ready**: assign an agent and sprint, then move to `doing`.
   - **doing**: the card already runs; report the status.
3. When the card is in **ready**:
   - Run `kanban-card-assign card_id="$ARGUMENTS" agent="claude"`.
   - Confirm an active sprint exists and assign the card to it.
   - Run `kanban-card-move card_id="$ARGUMENTS" status="doing"`.
4. Run the workspace auto-bind from step 5 above.
