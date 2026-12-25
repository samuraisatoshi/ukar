---
title: "domain-agents - domain-specialized AgentProfile and real executor gap (EP-A2A-REAL-EXECUTOR)"
domain: tools
tags: [agent, domain-agent, spawn, launch-domain, agentregistry, a2a, process-supervisor, ukar-code, ownership]
related_tools: [agent_register, agent_spawn, agent_launch-domain, agent_instances-list, agent_instances-kill, agent_activate, kanban.agent-profile-epic-set, kanban.agent-context-resolve]
search_phrases:
  - how to create a domain-specialized agent in Ukar
  - why agent_spawn does not register the agent in the A2A roster
  - claude --background to launch a real domain agent
  - how to list or kill active domain agents with agent instances list and kill
  - agent_launch-domain is a stub what to do instead
  - EP-A2A-REAL-EXECUTOR ClaudeAgentProcessSupervisor
  - how to assign an agent to own an epic or domain in Ukar
  - difference between domain-agent and kanban agent-profile-epic-set
---
# domain-agents

## domain-agents

A domain-agent is an `AgentProfile` stored in Postgres (`agent_profiles`) through `agent_register` and specialized for one governance domain. The main agent spawns it on demand via `agent_spawn{agent_id}` to delegate cards or cardtasks in that domain.

It differs from in-session `*-governance-ukar` skills, which run as slash commands inside the same agent. EP-104 planned spawnable agents per skill; CD-DOMAIN-AGENTS-W1 closed the gap for `devops`, `iac-cloud`, `deploy`, `security`, and `contract-governance`.

It also differs from `kanban.agent-profile-epic-set` and `-card-set` (see `[[kanban-agent-profile-workflow]]`). Those store passive context inherited by any agent on the epic or card. A domain-agent is an active named persona. Compose the two primitives manually; neither replaces the other.

## domain-agents-parameters

Build each profile deterministically from five parts:
1. One persona paragraph naming the domain.
2. The four canonical guardrails from `MEMORY.md` (domainmap/rag search, oracle lookup, section file tools, and SOLID+DDD+LOC+SDD-TLA).
3. The `## Authority` section copied verbatim from the matching `*-governance-ukar.md` skill (or domain oracle guide when no skill exists).
4. The `## Guardrails` section copied verbatim from the same source.
5. The domain-tag memory protocol below.

### Registration and lifecycle parameters
- `agent_register` and `agent_update`:
  - `id` (required): kebab-case matching `^[a-z][a-z0-9-]{0,63}$`.
  - `displayName`: display label.
  - `role` (required): `orchestrator`, `specialist`, `reviewer`, `tester`, `documenter`, `security_auditor`, `architect`, or `devops`.
  - `systemPrompt`: max 10,000 bytes.
  - `modelPrimary`: primary model ID.
  - `capabilities`: max 20 tags.
  - `allowedTools`: 1:1 restricted glob list per profile (omitted means unrestricted).
- Profiles start with `status=draft`. Use `agent_activate{id}` and `agent_deactivate{id}` to change status.
- `agent_spawn{agent_id, mode?}` defaults to `mode: "native"` (ADR-016), returning `{ health: "native", mode: "native", agent_id, system_prompt, allowed_tools, capabilities, worker_brief }` without creating phantom `localhost:9000` rows in `agent_instances`. Pass `mode: "external"` only for legacy scheduler behavior.
- `agent_launch-domain{agent_name, model_override}` and `agent_spawn-adk` are **deprecated** (ADR-016) and return `deprecated: true` with migration guidance to `swarm.start (runtime="native")` or `agent.spawn (mode="native")`. Max concurrent launches on `agent_launch-domain` is 5 (SEC-031).
- `squad.create`, `squad.route`, and `squad.status` persist in PostgreSQL (`agent_squads`, migration `0168`) strictly scoped by `workspace_id`.
- `agent_instances-list` is read-only and requires no auth.
- `agent_instances-kill{instance_id, registration_token}` is destructive and requires `registration_token` matching `UKAR_AGENT_TOKEN`.

### Domain-tag memory protocol
Bind memory by domain tag, never by session or instance. Spawns are ephemeral (`kind=spawned`); domains persist.
- Bootstrap: run `context_search workspaceId=<ws> tags="domain:<name>" q="<one short keyword>"` before acting.
- Completion: run `context_note-add workspaceId=<ws> content="<...>" tags=["domain:<name>"]`.
- Do not use `workspace_kb` (reserved for curated lessons learned) or `sessionId` (not a search filter).

## domain-agents-example

```
agent_register id="billing-governance-agent" role="specialist" modelPrimary="claude-sonnet-4-6" allowedTools=["billing_*","rag_oracle-search","context_note-add","context_search"] systemPrompt="<persona+canonical guardrails+Authority+Guardrails+memory protocol>"
agent_spawn agent_id="billing-governance-agent"
# When delegating via the Agent tool: pass the registered systemPrompt as the subagent prompt (allowedTools enforcement is soft/prompt-level)
```

## domain-agents-errors

### context_search pitfalls
- `context_search.q` runs substring/ILIKE matching, not tokenized or semantic search. Multi-word phrases fail silently and return `null` when words do not appear contiguously. Always pass one distinctive keyword.
- `tags` does not apply strict AND with `q`. Notes from other domains matching `q` can appear too. Always check each result's `tags` field.

### HTTP errors
- `agent_register` or `agent_update` without `id` returns 400 `"id is required"`. Invalid kebab-case `id` returns 400 with validation details.
- Unknown `role` returns 400 `"unknown role: <role>"`.
- `systemPrompt` over 10,000 bytes returns 400 `"systemPrompt exceeds 10 000 bytes"`.
- Over 20 `capabilities` tags returns 400 `"capabilities must not exceed 20 tags"`.
- `agent_register` on an existing `id` returns 409. Use `agent_update` to edit an existing profile.
- Mutating a `builtIn` profile returns 403.
- Unknown `id` in `agent_activate` or `agent_profile` returns 404.
- Calling `agent_activate` on an active profile or `agent_deactivate` on an inactive profile returns 422.
- `agent_spawn` with empty `agent_id` returns 400 `"agent_id is required"`. Unknown profile returns 404 `"agent profile not found: <id>"`.
- `agent_instances-kill` without `instance_id` returns 400. Missing `UKAR_AGENT_TOKEN` at boot returns 503 `"agent auth not configured"`. Wrong token returns 401 `"invalid registration token"`.

`agent_update` previously returned 500 (fixed by CD-AGENTREGISTRY-UPDATE-BUG). It now merges omitted or zero-value fields with the stored profile. It cannot clear a field, so plan `systemPrompt`, `allowedTools`, and `capabilities` carefully on initial registration.

## domain-agents-antipatterns

- Do not rewrite the `Authority` or `Guardrails` sections of an existing `*-governance-ukar.md` skill. Copy them verbatim. Derive from the domain oracle guide only when no skill exists.
- Do not call `task.submit` or `agent_spawn` before `agent_activate`. Profiles start as `draft`, and `task.submit` requires `status=active` (otherwise 422 `ErrAgentNotActive`, fixed in CD-A2A-HANDOFF-SPECIALIST-STUCK). Follow `agent_register -> agent_activate -> task.submit` or `agent_spawn`.
- Do not rely on `agent_spawn`, `task.submit`, and `agent.handoff` alone for autonomous background work. `SpawnForCapability` does not call the real supervisor yet (pending `CD-A2A-SPAWN-WIRING`). No executor answers `agent_health`, `Acknowledge`, or `Complete`.
  - Workaround 1: use the Claude Code Agent tool with the registered `systemPrompt` as the brief (CD-DOMAIN-AGENTS-W2).
  - Workaround 2: call `ClaudeAgentProcessSupervisor` or `agent.instances-*` directly. It runs `claude --background` (headless). `--bg` ignores `--session-id` and assigns its own `sessionId` as `InstanceID`. Check liveness and stop with `claude agents --json` and `claude stop`, not raw PIDs.
- Do not assume domain-tag memory depends on confirmed handoffs or tasks. Each new spawn recovers prior context through tagged `context_search` regardless.
