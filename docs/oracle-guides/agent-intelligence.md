---
title: "agent-intelligence - Reasoning and conversational behavior for agents in Ukar"
domain: tools
tags: [agent, think, reflexion, smalltalk, reasoning, intelligence, ukar-code]
related_tools: [agent_think, agent_smalltalk-stats, agent_smalltalk-toggle]
search_phrases:
  - how to trigger a structured reasoning cycle in Ukar
  - how to check agent smalltalk statistics in Ukar
  - how to enable or disable smalltalk mode in Ukar
  - agent think reflexion reasoning smalltalk toggle stats
  - how an Ukar agent reasons before acting
---

## agent-intelligence

Use these tools for agent reasoning and conversational behavior in `ukar-code`.

- `agent_think workspaceId="W"`: runs a structured reasoning cycle (decomposition, analysis, synthesis). It returns a reasoning object with confidence and assumptions. Use it for explicit deliberation before an action.
- `agent_smalltalk-stats workspaceId="W"`: returns conversational exchange stats for the current session. Use it to debug agents stuck in chat loops or off-domain replies.
- `agent_smalltalk-toggle workspaceId="W"`: enables or disables smalltalk mode. When disabled, the agent rejects out-of-scope messages with a standard reply.

## agent-intelligence-parameters

### `agent_think`

- `workspaceId`: required.
- `question`: required string (the question to analyze).
- `context`: optional string (extra context).
- `depth`: optional (`"shallow"|"deep"`, default `"shallow"`).
- Returns: `{reasoning: {steps: [...], conclusion: string, confidence: float, assumptions: [...], alternatives: [...]}}`.

### `agent_smalltalk-stats`

- `workspaceId`: required.
- `session_id`: optional (default: current session).
- Returns: `{total_messages, smalltalk_count, work_count, ratio: float, last_smalltalk_at}`.

### `agent_smalltalk-toggle`

- `workspaceId`: required.
- `enabled`: required boolean.
- Returns: `{smalltalk_enabled: bool}`.

## agent-intelligence-example

```
# Reason about a refactoring approach
agent_think workspaceId="UKAR" question="Should I create a new aggregate for CardTask or extend the existing Card aggregate?" context="CardTask has 8 own fields and an independent FSM" depth="deep"
# Returns: {reasoning:{conclusion:"Separate aggregate - independent FSM indicates its own bounded context", confidence:0.85, ...}}

# Check if the session produces too much smalltalk
agent_smalltalk-stats workspaceId="UKAR"
# Returns: {total_messages:47, smalltalk_count:12, work_count:35, ratio:0.26}

# Disable smalltalk for a focused implementation session
agent_smalltalk-toggle workspaceId="UKAR" enabled=false
# Returns: {smalltalk_enabled:false}
```

## agent-intelligence-errors

- `agent_think` without Ollama available: returns 503 `"reasoning backend unavailable"`. It uses a local model for deliberation steps.
- `agent_think` with empty `question`: returns 422.
- `agent_smalltalk-toggle` without `enabled`: returns 422 `"enabled is required"`.
- `agent_smalltalk-stats` without an active session: returns zeros, not an error.

## agent-intelligence-antipatterns

- Do not call `agent_think` for simple decisions. It runs multiple internal LLM calls and costs more. Reserve it for design choices with real trade-offs.
- Watch `agent_smalltalk-stats` for `ratio > 0.4`. That means the agent drifts off domain. Inspect the system prompt or capabilities.
- Do not disable smalltalk with `agent_smalltalk-toggle enabled=false` when users expect natural chat. Use it only for purely functional agents (workers or analyzers).
- `agent_think` returns `confidence`, but it does not block execution. The orchestrator decides whether to proceed when `confidence < 0.7`.
