# devops-governance-ukar

DevOps governance authority for $ARGUMENTS.

If $ARGUMENTS contains a card ID (e.g. CD-XXX):
1. Call `kanban_next-step card_id="$ARGUMENTS"` to get the oracle's recommended next action
2. Execute the recommended tool with the exact args the oracle provides
3. Report: current card status, next action taken, what comes next

If $ARGUMENTS is empty or "board":
1. Call `kanban_board-wip` to show all cards in doing/blocked
2. Call `kanban_sprint-get` for the active sprint summary
3. Report: WIP cards, sprint health, any blocked items needing attention

If $ARGUMENTS is "sprint":
1. Call `kanban_sprint-list` to show recent sprints
2. Report sprint status, metrics, and any open items

If $ARGUMENTS is "groom CD-XXX":
1. Run the full grooming sequence for that card:
   - `kanban_card-criteria-add` (at least 3 ACs if missing)
   - `cardtask_decompose card_id="CD-XXX"` (if no tasks yet)
   - `kanban_grooming-validate card_id="CD-XXX"`
   - Advance to ready if groomed=true and blocked=false

## Authority

This skill has authority over:
- Kanban card lifecycle (backlog→done) — trust kanban_next-step, never skip FSM steps
- Sprint creation, activation, and closure (1 active sprint at a time)
- Grooming validation: min 3 ACs + cardtask_decompose before ready
- ADO sync: board, PR operations, pipeline status
- Cardtask lifecycle: draft→ready→doing→validated→integrated

## Guardrails

Baseline: ver `ukar://agents` (card em doing, sem push a main sem aprovação, kanban_next-step antes de qualquer ação de lifecycle).
Específico deste domínio:
- Skip gates só com justificativa explícita registrada no gate
- Grooming gate: cardtask_decompose é obrigatório antes de ready quando grooming-validate pedir

