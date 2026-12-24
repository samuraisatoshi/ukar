---
description: Executa o workflow de start de um card, guiado pelo oracle de governança (kanban_next-step)
---
Execute the card start workflow for card $ARGUMENTS.


If $ARGUMENTS is empty, run `kanban-board-view` and ask the user which card to start.

Otherwise:

1. Run `governance-next-step card_id="$ARGUMENTS"` to get the oracle's recommended next action
2. Follow the oracle's response — it will tell you the exact tool and args to call next
3. After each step, call `governance-next-step` again to get the next action
4. Repeat until the card is in **doing** status
5. Auto-bind workspace (CD-124): after the card reaches **doing**, call `kanban-card-get card_id="$ARGUMENTS"` and inspect the `targetWorkspaceId` field:
   - If `targetWorkspaceId` is present: call `workspace-set-context workspace_id="<targetWorkspaceId>"` and include in your output: `Auto-bind: component workspace set to <targetWorkspaceId>`
   - If `targetWorkspaceId` is absent: skip silently — no auto-bind, no error
6. Start a context session: `context-session-start purpose="$ARGUMENTS: <card title>"`
7. Report the card's brief via `kanban-card-brief card_id="$ARGUMENTS"`

The governance oracle handles all status-specific logic (grooming validation, sprint/agent assignment, scope doc creation). Trust its prescriptive output instead of hardcoding the workflow. Scope doc creation is CONDITIONAL per the vault-ssot-policy (`rag_oracle-search query="vault ssot policy" domain="governance"`; canonical guide at `docs/oracle-guides/vault-ssot-policy.md`): only create one when the card carries narrative content beyond its `description` (architectural decision, risk, multi-package design) — a trivial/medium card with a complete description + ≥2 criteria gets no doc.

## Manual fallback (if oracle unavailable)

If `governance-next-step` is not available, use this sequence:

1. `kanban-card-get card_id="$ARGUMENTS"` to see current state
2. Based on status:
   - **backlog**: move to grooming, add AC, validate grooming, move to ready. Scope doc (`scope-docs/<CD-ID>-scope.md`; taxonomia em migração — CD-VAULT-TAXONOMY-MIGRATION) só se houver conteúdo narrativo além da `description` (decisão arquitetural, risco, desenho multi-pacote) — ver política em `rag_oracle-search query="vault ssot policy" domain="governance"` (`docs/oracle-guides/vault-ssot-policy.md`). Card trivial/médio com description + ≥2 AC completos NÃO gera doc.
   - **grooming**: `kanban-grooming-validate`, complete missing items, move to ready
   - **ready**: assign agent + sprint, move to doing
   - **doing**: already started — report status
3. When in **ready**:
   - `kanban-card-assign card_id="$ARGUMENTS" agent="claude"`
   - Ensure active sprint, assign card
   - `kanban-card-move card_id="$ARGUMENTS" status="doing"`
4. Apply workspace auto-bind (same as step 5 above)