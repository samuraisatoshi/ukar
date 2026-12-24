---
title: "qa-decision - inter-agent question and decision protocol"
domain: patterns
tags: [qa, decision, inter-agent, channel, question, answer]
related_tools: [qa_ask, qa_answer, qa_decide, qa_list, qa_status]
search_phrases:
  - how to send a question to another agent with the QA protocol
  - how to answer and decide an inter-agent question
  - how to list open questions in a QA channel
  - how to formalize a contract decision between agents
  - lifecycle of a QA entry between agents
---

## qa-decision-overview

QA is the compact inter-agent communication protocol in Ukar. It replaces long messages with short structured questions (500 characters or fewer) tracked in channels.

The entry lifecycle is `open -> answered -> decided`.

- `qa_ask channel="<channel>" slug="<label>" question="<question<=500>" target_agent="<name>" asked_by="<name>"` opens an entry.
- `qa_answer channel="<channel>" entry_id="<id>" answer="<answer<=500>" answered_by="<name>"` moves an entry from `open` to `answered`.
- `qa_decide channel="<channel>" entry_id="<id>" decision="<decision>" decided_by="<name>"` moves an entry from `answered` to `decided`.
- `qa_list channel="<channel>"` lists entries with an optional `status` filter (`open|answered|decided`).
- `qa_status channel="<channel>" entry_id="<id>"` returns full details for one entry.

Use `file_refs` for long context. Never put documents or code blocks inside `question`, `answer`, or `decision`.

## qa-decision-parameters

- `qa_ask`: `channel`, `slug`, `question`, `target_agent`, and `asked_by` are mandatory.
  - `question` limit is `500` characters. Put longer content in `file_refs` (array of absolute paths).
  - `channel` uses lowercase-hyphen format (for example, `project-sync`, `oracle-review`).
- `qa_answer`: `channel`, `entry_id`, `answer`, and `answered_by` are mandatory.
- `qa_decide`: `channel`, `entry_id`, `decision`, and `decided_by` are mandatory.
- `qa_list`: `channel` is mandatory. `status` accepts `open|answered|decided`.
- `qa_status`: `channel` and `entry_id` are mandatory.
- Entry ID format is `Q001-<slug>`.

## qa-decision-example

```text
# agent A sends a question
qa_ask channel="oracle-review" slug="guide-domain-choice" question="Should workspace-kb.md use domain=patterns or domain=governance?" target_agent="arch-agent" asked_by="dev-agent"
# returns: {entry_id: "Q001-guide-domain-choice", status: "open"}

# agent B answers
qa_answer channel="oracle-review" entry_id="Q001-guide-domain-choice" answer="domain=patterns - KB is a knowledge capture pattern, not governance enforcement" answered_by="arch-agent"

# formalize the decision
qa_decide channel="oracle-review" entry_id="Q001-guide-domain-choice" decision="workspace-kb.md uses domain=patterns" decided_by="arch-agent"

# list open entries
qa_list channel="oracle-review" status="open"

# read full entry status
qa_status channel="oracle-review" entry_id="Q001-guide-domain-choice"
```

## qa-decision-errors

- `qa_ask` missing mandatory fields: returns `400`.
- `question` longer than `500` characters: returns `422` `"question exceeds 500 chars"`.
- `channel` with spaces or uppercase letters: returns `422`.
- `qa_answer` with a missing `entry_id`: returns `404`.
- `qa_answer` on an entry already `answered` or `decided`: returns `422` `ErrInvalidTransition`.
- `qa_decide` before `qa_answer`: returns `422`.
- `qa_list` with a missing `channel`: returns an empty array (not `404`).

## qa-decision-antipatterns

- Do not put documents or code blocks inside `question`. Use `file_refs`.
- Do not skip `qa_answer` before `qa_decide`. The state machine requires `answered` before `decided`.
- Do not use long channel names or spaces. Use lowercase-hyphen names.
- Do not use QA for one-way notifications. Use `agent_send` for one-way messages. QA handles question, answer, and decision flows.
