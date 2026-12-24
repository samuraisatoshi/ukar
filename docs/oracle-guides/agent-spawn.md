---
title: "agent-spawn - Instantiate a registered AgentProfile (spawn/spawn-adk/spawn-validate)"
domain: tools
tags: [agent, spawn, adk, validate, instance, agentregistry, ukar-code]
related_tools: [agent_spawn, agent_spawn-adk, agent_spawn-validate]
search_phrases:
  - how to spawn an instance of a registered agent profile
  - difference between agent_spawn and agent_spawn-adk
  - how to validate a spawn without creating the instance
  - agent spawn adk validate instance idempotent
  - why agent_spawn does not launch a real process yet
---

## agent-spawn

`agent.spawn` and `agent.spawn-adk` instantiate an `AgentProfile` registered via `agent.register` (see [[agent-lifecycle]]). They do not create a new agent from a free prompt.

`agent.spawn agent_id="<id>"` is **idempotent**. It returns the existing healthy instance if one exists for `agent_id`. Otherwise, it inserts a new `agent_instances` row with status `starting`.

`agent.spawn-adk` does the same and also checks `model_override` against the allowlist.

### Known gap (EP-A2A-REAL-EXECUTOR)

`agent.spawn` inserts the `agent_instances` row, but it **does not launch a real process**. `AgentSchedulerService.SpawnForCapability` does not yet call `AgentProcessSupervisor.Spawn` (open card `CD-A2A-SPAWN-WIRING`).

`ClaudeAgentProcessSupervisor` exists and works via `claude --background` (see [[domain-agents]] and [[agent-lifecycle]]). `agent.spawn` does not yet call it.

Today, the instance starts in `starting` and becomes `healthy` only when an external caller hits `agent.health` with `instance_id`. To delegate real work, use the Claude Code Agent tool with the profile `systemPrompt`. Or manage externally spawned processes with `agent.instances-list` and `agent.instances-kill` (see [[domain-agents]]).

## agent-spawn-parameters

### `agent.spawn`

- `agent_id`: required (existing registered profile).
- Returns: `{instance_id, status, ...}`.

### `agent.spawn-adk`

- `agent_id`: required.
- `model_override`: optional. Allowlist: `anthropic/claude-sonnet-4-6`, `anthropic/claude-opus-4-8`, `anthropic/claude-haiku-4-5`. Returns 422 if outside the allowlist.
- Returns: `{instance_id, model}`.

### `agent.spawn-validate`

- `agent_id` and `model_override`: optional. Dry-run; does not spawn an instance.
- Checks `agent_id` format, profile existence, and `model_override` allowlist.
- Returns: `{valid, agent_id, model, errors}`.

## agent-spawn-example

```
# Spawn (or reuse) an instance of a registered profile
agent.spawn agent_id="billing-governance-agent"
# -> {instance_id:"...", status:"starting"} (or the existing healthy instance)

# Spawn with a model override checked against the allowlist
agent.spawn-adk agent_id="billing-governance-agent" model_override="anthropic/claude-opus-4-8"

# Validate without spawning
agent.spawn-validate agent_id="billing-governance-agent" model_override="anthropic/claude-sonnet-4-6"
# -> {valid:true, agent_id:"billing-governance-agent", model:"anthropic/claude-sonnet-4-6", errors:[]}
```

## agent-spawn-errors

- `model_override` outside allowlist: `agent.spawn-adk` returns 422. `agent.spawn-validate` returns `valid:false` with `errors:[...]` and no HTTP error.
- Missing profile `agent_id`: returns 404.
- Repeated `agent.spawn` when a `healthy` instance exists: returns that existing instance. This is idempotency, not an error.

## agent-spawn-antipatterns

- Do not confuse this with `agent.register` (see [[agent-lifecycle]]). Spawn requires an existing profile and creates no new configuration.
- Do not assume `agent.spawn` starts a live process that handles `agent.health` or A2A. Today it creates only an `agent_instances` row with no executor. Background handoffs or tasks fail silently.
- Run `agent.spawn-validate` before spawning with an untested `model_override`. It creates no instance and catches allowlist errors early.
