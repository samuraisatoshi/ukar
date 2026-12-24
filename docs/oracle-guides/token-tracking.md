---
title: "token-tracking — LLM token usage tracking per session"
domain: tools
tags: [token, tracking, cost, agent, card, sprint, report]
related_tools: [token_record, token_summary, token_history, token_agent-report, token_card-report, token_sprint-report, token_epic-report]
search_phrases:
  - how to record token usage for a work session
  - how to get token consumption report by card or sprint
  - how to view workspace token usage history
---

## token-tracking

Token tracking records LLM usage across Ukar.

- `token_record`: records one usage event with `agentId`, `model`, `inputTokens`, and `outputTokens`. Accepts optional `cardId`, `sprintId`, and `requestId` (idempotency key).
- `token_summary`: returns global workspace totals (`total_tokens`, `record_count`, `unique_agents`, `cards`, `sprints`).
- `token_history`: returns recorded events in chronological order.
- `token_agent-report`: aggregates usage by agent.
- `token_card-report`: aggregates usage by card. Accepts optional `cardId` filter.
- `token_sprint-report`: aggregates usage by sprint.
- `token_epic-report`: aggregates usage by epic.

Every report returns input token totals, output token totals, and record counts.

## token-tracking-parameters

- `token_record`: requires `agentId`, `model`, `inputTokens`, and `outputTokens` (all >= 0). `requestId` enforces idempotency and deduplicates repeated events. `cardId` and `sprintId` are optional context strings.
- `token_summary`: takes no parameters.
- `token_card-report`: accepts optional `cardId`. Omit it to include all cards.
- `token_agent-report`, `token_sprint-report`, `token_epic-report`: take no required parameters.

## token-tracking-example

```
# Record token usage
token_record agentId="dev-agent" model="claude-sonnet-4-6" inputTokens=15000 outputTokens=3500 cardId="CD-1080" sprintId="SP-EP108-W2"

# Record with idempotency key
token_record agentId="dev-agent" model="claude-sonnet-4-6" inputTokens=8000 outputTokens=2000 requestId="req_abc123"

# Global summary
token_summary
# Returns: {total_tokens: 45000, record_count: 12, unique_agents: 3, ...}

# Report by card
token_card-report cardId="CD-1080"

# Report by sprint
token_sprint-report

# Event history
token_history
```

## token-tracking-errors

- Missing `agentId`, `model`, `inputTokens`, or `outputTokens` in `token_record` returns 400.
- Negative `inputTokens` or `outputTokens` returns 422.
- Duplicate `requestId` deduplicates silently and returns no error.
- `token_summary` on an empty workspace returns zeros, not 404.

## token-tracking-antipatterns

- Do not omit `cardId` and `sprintId` when recording card work. Reports cannot aggregate those dimensions without them.
- Do not reuse one `requestId` for different events. It deduplicates silently and drops the new record.
- Do not use `token_summary` instead of `token_card-report`. Summary returns global totals only; reports break usage down by dimension.
