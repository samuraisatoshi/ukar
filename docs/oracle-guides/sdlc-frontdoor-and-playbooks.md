title: "SDLC front-door, typed playbooks, worker contract, and Attack-the-Premise gate"
namespace: oracle
domain: governance
tags: [sdlc, frontdoor, prompts, playbooks, principles, worker-contract, premise-gate]
related_tools: [kanban.next-step, cardtask.validate, cardtask.dispatch, kanban.agent-context-resolve]
search_phrases:
  - "How do I read Ukar playbooks and engineering principles"
  - "ukar://playbooks ukar://principles MCP prompts"
  - "Attack-the-Premise gate consecutive failures premise_check_required"
  - "WorkerContractHeader immutable subagent rules"

## mcp-frontdoor-and-resources
`ukar-mcp` keeps server startup instructions under **150 tokens**. It exposes SDLC guidance on demand:
- **7 MCP Prompts**: `ukar-start-card`, `ukar-groom`, `ukar-bugfix`, `ukar-feature`, `ukar-refactor`, `ukar-review-gate`, `ukar-handoff`.
- **Playbook resources**: `ukar://playbooks/{type}` (`feature`, `bugfix`, `refactor`, `investigation`, `performance`, `security`, `formal-spec`).
- **Principle resources**: `ukar://principles/{id}` (8 atomic engineering principles).

## typed-playbooks-in-next-step
Live HTTP and MCP responses from `kanban.next-step` add these fields to every card:
- `work_type`: Classified work type.
- `playbook_steps`: Ordered checklist for the current column of the card.
- `principles`: Relevant atomic principles.

Cards can enable strict `doing -> review` skip-citation checks. Set `playbook_strict: "true"` or `playbook_dispositions` metadata on the card.

## worker-contract-and-premise-gate
`cardtask.dispatch` and `kanban.agent-context-resolve` inject the immutable `WorkerContractHeader`. Workers must stay inside their assigned worktree and cardtask. Workers must label evidence as `measured`, `inferred`, or `guess`. Workers must never bypass gates.

After **2 consecutive validation failures** (`PremiseGateThreshold = 2`), migration `0164` sets `premise_check_required = true` on `card_tasks`. `kanban.next-step` then locks the `doing` card with `Intent: "verify-premise"`. Pass `premise_verified_id` and `premise_evidence_kind: "measured"` to `cardtask.validate` to clear the lock. The `premise_verified_id` value must differ from `failed_premise_id`.
