---
title: "reflexion — multi-cycle structured reasoning via Ollama"
domain: patterns
tags: [reflexion, reasoning, ollama, producer, reviewer, cycles]
related_tools: [reflexion]
search_phrases:
  - how to use reflexion for multi-cycle structured reasoning
  - how to analyze a complex decision with Ollama producer and reviewer
  - how to get pros, cons, and a recommendation with reflexion
  - when to use reflexion before a technical decision
---

## reflexion-overview

Reflexion uses a producer-reviewer loop for structured reasoning on complex decisions with local Ollama. `reflexion` runs producer and reviewer cycles until they converge. The producer outputs `{analysis, pros, cons, recommendation, confidence_score}`. The reviewer returns `ACCEPT`, `REVISE`, or `REJECT` and repeats until `ACCEPT` or `max_cycles`. The tool returns `{cycles_run, final_verdict, session}`. Use `reflexion` when confidence stays below 0.8 (after 8 cycles), for architectural trade-offs, or before irreversible choices. `model` accepts `gpt-oss` (default), `gemma4`, or `llama3.2`. `max_cycles` accepts 0 to 5 (default 3). `context` is an optional key-value map added to the producer prompt.

## reflexion-parameters

`reflexion` requires `question`, the decision or question to analyze, with no character limit. Optional `model` accepts `gpt-oss`, `gemma4`, or `llama3.2` (default `gpt-oss`). Optional `max_cycles` is an integer from 0 to 5. A value of 0 uses the default of 3. Optional `context` is a string key-value map injected into the producer prompt for extra context.

## reflexion-example

```text
# Analyze an architectural decision
reflexion question="Should workspace-kb.md use domain=tools or domain=patterns? Is KB a capture pattern or a tool?"

# Use extra context and an alternate model
reflexion question="Should we create a separate guide for context-todo when it has only 3 tools?" model="gemma4" max_cycles=2 context={"existing_guides":"39","domain_tools_reqs":"canonical sections: parameters example errors antipatterns"}

# Returns:
# {
#   cycles_run: 2,
#   final_verdict: "ACCEPT",
#   session: {
#     analysis: "context-todo is a distinct tool with its own FSM...",
#     pros: ["separate visibility", "dedicated search_phrases"],
#     cons: ["short guide, lower density"],
#     recommendation: "create a separate guide",
#     confidence_score: 0.85
#   }
# }
```

## reflexion-errors

`reflexion` without `question` returns 400. An invalid `model` returns 422 with `unknown model`. `max_cycles` above 5 returns 422. If Ollama is unavailable, it returns 500 with `producer error: connection refused`. Check that Ollama runs locally. `max_cycles=0` runs 3 cycles, not zero. A `confidence_score` below 0.8 after `max_cycles` means the reviewer did not converge. Revise `question` or raise `max_cycles`.

## reflexion-antipatterns

Do not use `reflexion` for simple checks such as reading a file or confirming an API. Local Ollama calls are slow and costly. Do not treat `confidence_score` below 0.8 as a hard failure. It signals real trade-offs that need human review. Do not use `model="gemma4"` for Go code questions. Use `gpt-oss` instead. Do not ignore the `cons` field. When `pros` and `cons` weigh the same, the recommendation can be arbitrary.
