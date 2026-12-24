---
title: "agent-lifecycle - CRUD registry for AgentProfile in Ukar (register/update/activate/deactivate/list/profile)"
domain: tools
tags: [agent, lifecycle, register, update, activate, deactivate, list, profile, agentregistry, ukar-code]
related_tools: [agent_register, agent_update, agent_activate, agent_deactivate, agent_list, agent_profile]
search_phrases:
  - how to register an agent profile in Ukar
  - how to activate or deactivate an agent profile in Ukar
  - how to list agent profiles by capability status or role
  - how to update systemPrompt or modelPrimary on an agent profile
  - difference between agent_register and agent_spawn
  - agent register update activate deactivate list profile lifecycle
---

## agent-lifecycle

Manage `AgentProfile` (`internal/domain/agentregistry/profile.go`) with these CRUD tools. A profile stores static agent configuration (persona, model, capabilities). It differs from a running instance (`agent.spawn` and `agent.spawn-adk`; see [[agent-spawn]]).

`agent.register` creates a profile in `draft` status. Run `agent.activate` before `task.submit`, or the server returns 422 `ErrAgentNotActive`.

You cannot change `builtIn=true` system profiles with `agent.update`, `agent.activate`, or `agent.deactivate`. Those calls return `ErrBuiltInMutationDenied`.

## agent-lifecycle-parameters

### `agent.register`

- `id`: required (2-64 chars, `^[a-z][a-z0-9-]*$`).
- `displayName`: optional.
- `role`: optional (`orchestrator|specialist|reviewer|tester|documenter|security_auditor|architect|devops`).
- `systemPrompt`: optional (10,000 bytes or fewer).
- `modelPrimary`: optional.
- `capabilities`: optional array (20 tags or fewer).
- `allowedTools`: optional globs.

### `agent.update`

Uses the same shape as `agent.register`. You must supply `id`.

Omitted or zero-value fields always keep the stored value. They never clear a field. Plan `systemPrompt` and `capabilities` carefully on the first `agent.register` call.

### `agent.activate` and `agent.deactivate`

- `id`: required only parameter.

### `agent.list`

- Optional filters: `capability`, `status` (`draft|active|inactive`), or `role`.
- The handler applies only one filter per call. Priority order is `capability`, then `status`, then `role`.

### `agent.profile`

- `id`: required.
- Returns the full profile, including `systemPrompt` (which `agent.list` omits).

## agent-lifecycle-example

```
# Register (starts in draft)
agent.register id="billing-governance-agent" role="specialist" modelPrimary="claude-sonnet-4-6" capabilities=["billing_*"] systemPrompt="<persona+guardrails+Authority>"

# Activate before any task.submit call works
agent.activate id="billing-governance-agent"

# List by status
agent.list status="active"

# Read the full profile (includes systemPrompt)
agent.profile id="billing-governance-agent"

# Update (omitted fields keep the old value)
agent.update id="billing-governance-agent" modelPrimary="claude-opus-4-8"

# Deactivate
agent.deactivate id="billing-governance-agent"
```

## agent-lifecycle-errors

- `agent.register` with an existing `id`: fails with `"profile already exists"`. Use `agent.update` instead.
- `agent.update`, `agent.activate`, or `agent.deactivate` on a `builtIn=true` profile: returns `ErrBuiltInMutationDenied`.
- `agent.activate` on an `active` profile: returns `ErrAlreadyActive`.
- `agent.deactivate` on an `inactive` profile: returns `ErrAlreadyInactive`.
- Concurrent writes: `RegisterAgent`, `UpdateAgent`, `ActivateAgent`, and `DeactivateAgent` use `SaveConditional` (compare-and-swap on `updated_at`). A stale second write returns `ErrConcurrentUpdate` (409) instead of overwriting (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS).

## agent-lifecycle-antipatterns

- Do not confuse this group with instance spawn. `agent.register` stores configuration only. Nothing runs until you call `agent.spawn`, `agent.spawn-adk` (see [[agent-spawn]]), or Claude Code Agent tool with `systemPrompt`.
- Do not omit a field in `agent.update` to clear it. Omission keeps the old value. Pass an explicit value if the backend accepts it.
- Do not confuse `agent.iam` and `agent.roster` (session A2A identity; see [[agent-comm]]) with this group (profile configuration). They are separate systems.
