# Kanban lifecycle rules

## Kanban lifecycle (mandatory for work over 15 minutes)
The hierarchy is roadmap, release, epic, sprint, card and cardtask.
The pipeline is backlog, grooming, ready, doing, review, tested and done. Never skip a step.
Without a card in doing, change no file. When the card has cardtasks, a cardtask must be in doing too.
Before any card action, run kanban_next-step with the card id. It returns the next step.
Never create TODO.md, PLAN.md or ROADMAP.md. Use the kanban.
Never put a spec in a card description. The spec lives in the scope doc in 12-Scope-Docs, and the card links to it.

### Before you code
Groom the card. Write a scope doc with vault_create-document, and link it with kanban_card-scope-doc.
The scope states the problem, the value and the boundaries. It has no class names, no signatures and no code.
Add at least 2 acceptance criteria and an estimate. Link the card to an epic or a sprint. Run kanban_grooming-validate. Then move the card to ready.
Keep the card description within 1,000 characters, each criterion within 400, with at most 6 criteria and 4 cardtasks. Put the spec in a vault doc. A bigger spec is an epic: split it. A workspace on card policy v2 gets orders from kanban_grooming-validate. The card tools refuse a write over a limit with HTTP 422.
Under card policy v2 a card leaves grooming only when it is sufficient. It needs a title, 40 characters of description, a ref to the vault doc and two criteria.
Under card policy v2 the vault doc of a card must be a spec. It has 6,000 characters at most and the sections Problem, Value, Operation, Boundaries and Deliveries. Operation has 2 numbered steps at least. The doc has no fenced code. kanban_grooming-validate reads the doc once and gives the orders.
Under card policy v2 the section Deliveries is a numbered list of 1 to 4 items. Each item is one cardtask. cardtask_decompose with no units makes one task for each delivery, and it answers 422 when the doc has no usable list. kanban_grooming-validate gives an advisory note for each delivery with no task and for each task with no delivery.
Under card policy v2 the text of a card and of its vault doc must pass the ASD-STE100 lint. The card tools refuse a text that fails it with HTTP 422. kanban_grooming-validate gives the same orders.
Assign an agent and a sprint. Move the card to doing. Run context_session-start.
Decompose a non-trivial card with cardtask_decompose. Never implement a whole card as one undifferentiated run.
Move each cardtask to doing with cardtask_move before you start it.

### After you code
The build and the tests pass with zero errors. Meet the acceptance criteria and the gate tasks.
Move the card to review, then to tested, then to done. The commit cites the card.
Update the vault. After a non-trivial card, run workspace_kb-add and workspace_kb-publish.
When all cardtasks are done, run cardtask_integrate with the card id.
At the end of a session, run handoff_generate and publish the KB drafts.

## Enforcement
In Claude Code, the hooks scripts/hooks/guardrails.js and scripts/hooks/kanban-gate-check.js enforce these rules. An error blocks, and a warning advises.
In OpenCode, the plugin adapter enforces them as far as it is implemented. Follow the rules by hand where a hook is missing.

## Quality gates
- Doing to review: the build has 0 errors, tests pass, new behavior has coverage, and no secret or debug output remains.
- Review to tested: check the acceptance criteria against the running code, including edge and error paths.
- Tested to done: update the vault or the KB. The commit cites the card.
A card that adds or changes an MCP tool handler meets the Slim Response Gate. A mutation answers {ack,id}. A list answers {count,items:[stubs]}, as in architecture/slim-response-standard.md.

### Risk and money-path work (stricter)
This applies when a card touches tenant isolation, cash, inventory or another write path where a loss is critical.
Before doing to review, meet the workspace financial quality standard: a coverage floor, mutation testing and integration evidence.
Never weaken an isolation or tenant check to make a suite pass.
The concrete commands, module lists and DSN roles live in the quality standard of the vault.

### Security baseline (edge mini-server and SaaS, non-negotiable)
The HTTP-facing edge mini-server and the SaaS share one bar: NIST, CIS, DAST, zero CVE and a WAF.
A lab or Podman setup is not an exemption. A cloud-only WAF that skips the mini-server is not enough.
The concrete controls live in the security and quality baseline note of the vault.
Before doing to review on HTTP-facing work, attach the evidence of zero CVE, DAST and WAF. Fail closed.
Never disable a WAF, DAST or CVE gate to make a suite pass, unless an explicit risk card allows it.
