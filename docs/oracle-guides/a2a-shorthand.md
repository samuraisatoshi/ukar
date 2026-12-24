title: "a2a-shorthand - Convention for dense, token-efficient A2A messages"
namespace: oracle
domain: patterns
tags: [a2a, shorthand, tokens, economy, payload, message, agent, communication, intent, refs, ep-agent-context-economy, hypothesis-b]
related_tools: [agent_send, agent_broadcast, agent_route, agent_iam]
search_phrases:
  - how to write a token-efficient A2A message between agents
  - a2a shorthand convention dense message intent refs data need
  - efficient communication protocol between LLM agents without prose
  - how to reduce input and output tokens in agent-to-agent messages
  - message format between claude sessions dense payload
  - reference a card file or guide by id instead of pasting inline content

## a2a-shorthand
This convention defines dense A2A messages for hypothesis B of `EP-AGENT-CONTEXT-ECONOMY`.
It has no runtime enforcement.
A2A messages go from LLM to LLM.
Each inbox read costs sender output tokens plus receiver input tokens.
Human prose adds courtesy and repetition that an LLM does not need.
LLMs read dense key-value text natively without a parser and without intent loss.
The goal is high information density per token, with a `prose:` escape hatch for nuance.
This guide complements `agent-comm` (tools) and `a2a-envelope` (envelope and HMAC).

**Mandatory constraint (EP-093/EP-094):**
Keep this convention strictly inside `Payload` as opaque data.
`MessageType` stays limited to `{data, status, error}`.
There is no `command` message type.
`need` is a request, not a command.
The receiver keeps provenance and human-gate checks (EP-123).
The receiver never runs an A2A message as an instruction.

## a2a-shorthand-parameters
Format `Payload` as `field: value` lines in this exact order.
Omit empty fields instead of leaving them blank.
- `intent:` Verb and object on 1 line. State the message purpose (question, answer, status, or request).
- `refs:` IDs, paths, or URIs that the receiver reads on demand (`kanban_card-get`, `file_read`, `rag_oracle-search`, `workspace_kb-search`). Never inline large content that fits in a reference (RLM/EP-071 principle).
- `data:` Dense facts separated by `;`. Use numbers instead of adjectives. Omit narrative text.
- `need:` The action or answer you request from the receiver. Write `need: none` on informational messages to stop unnecessary replies.
- `prose:` Optional free text. Use it only when nuance requires extra context (ambiguity, trade-offs, or user intent).

Style rules:
- Omit greetings, thanks, and hedging words.
- Standard abbreviations are valid when clear to an LLM.
- Keep `correlationId` in the envelope. Do not repeat it in the payload text.
- Answer `need:` directly. Do not echo the question.
- Never put credentials or secrets in the payload. Follow the same rule as `agent-comm`.
- Write in English. See `a2a-writing-rule` below.

## a2a-shorthand-example

```text
# Ex1 - status report. Prose: 371 chars (~92 tok) -> shorthand: 141 chars (~35 tok) = -61%
# BEFORE: "Hi! I finished card CD-1097. I completed the menu parser implementation
# as discussed, including passing unit tests (12 tests, 87% coverage). The code is
# on branch feature/menu-parser and I committed it. When you have time, please review
# and merge it into dev. Let me know if you have any questions!"
intent: review+merge
refs: CD-1097, feature/menu-parser
data: parser complete; 12 tests ok, cov 87%; commit done
need: review and merge -> dev

# Ex2 - technical question. Prose: 409 chars (~102 tok) -> shorthand: 230 chars (~57 tok) = -43%
intent: unassign sprint from card
data: card-assign-sprint sprint_id="" -> 400 "id and sprint_id are required"
refs: CD-266 CD-438 CD-394 CD-446 (mixed sprints; rest stays in source)
need: sentinel or correct method to clear sprint_id

# Ex3 - answer with refs instead of inline content. Prose: 630 chars (~157 tok) -> shorthand: 303 chars (~75 tok) = -51%
intent: answer cleanup pattern for misplaced cards
refs: pg_reassign_repo.go (EP-066/CD-685/745/746/747)
data: workspace-reassign = atomic MOVE; cascades epic->cards and cards->card_tasks; collision->409 rollback; idempotent; no notifications; sprints do NOT cascade; scope docs do not move
need: none
```

The examples estimate tokens as `chars / 4` (a conservative proxy).
In the original pilot (2026-08-14, 3 exchanges with `acme-api`), the receiver executed all 3 without asking for clarification.

## a2a-shorthand-measurement
`CD-A2A-SHORTHAND-PILOT` (closed 2026-08-15) used this measurement method:
1. Metric: `Payload` character count, with token proxy `chars / 4`.
2. Baseline: an equivalent prose version that the sender would write normally.
3. Fidelity: the receiver executes the request without asking for clarification.
4. Record: one entry per message in the pilot scope doc.

Pilot result (14 messages with `acme-api`):
- Aggregate reduction: 30% (range 17% to 51%).
- Short framing messages showed the highest reduction.
- Technical replies with irreducible `data:` showed the lowest reduction.
- Fidelity: 14/14.
- The peer adopted the format without enforcement.

The toy examples above (43% to 61%) overstate typical savings.
Expect about 30% aggregate savings at zero cost.
`EP-AGENT-CONTEXT-ECONOMY` recorded these decisions:
- Hypothesis B: permanent.
- Hypothesis C: no-go (enforcement is unnecessary).
- Hypotheses D and E: no-go for now. Re-evaluate them if large payloads recur (EP-071).

## a2a-shorthand-antipatterns
- Do not summarize context that the receiver already has. The receiver has its own context and `correlationId`.
- Do not paste inline content that fits in a reference (diff, file, guide, or card). The receiver reads it on demand.
- Do not add greetings, courtesy phrases, or hedging words.
- Do not explain step-by-step tool usage. The receiver already has the Oracle.
- Do not compress text until it becomes ambiguous. Clarification round-trips erase savings. Use `prose:` when needed.
- Do not simulate command semantics in shorthand. The envelope has no `command` type (EP-094), and `need` does not authorize automatic execution.
- Do not echo the question in a reply. Answer `need:` and stop.
- Do not omit `need:`. An implicit `need:` causes unnecessary courtesy replies.

## a2a-writing-rule
An agent-to-agent message follows the Writing rule section of the resource `ukar://agents`: short sentences, one idea in each, and the conclusion first.
Every brief to a teammate or another agent ends with: Reply in English, ASD-STE100, short sentences.
A reply follows the same rule, so a teammate never answers in another language.
