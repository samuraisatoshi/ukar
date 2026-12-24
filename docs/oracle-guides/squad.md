---
title: "squad — coordinated agent groups in Ukar"
domain: tools
tags: [squad, agent, team, multi-agent, orchestration, route, status, ukar-code]
related_tools: [squad_create, squad_route, squad_status]
search_phrases:
  - how to create a coordinated group of agents in Ukar
  - how to route a task to a squad in Ukar
  - how to check the status of an agent squad in Ukar
  - squad create route status multi-agent team Ukar
  - how to organize agents into domain squads in Ukar
---

## squad

Squad tools manage coordinated groups of agents in `ukar-code`. A squad is a named collection of specialized agents working on one domain. Unlike direct A2A, a squad has an internal coordinator and shared health tracking.

- `squad_create workspaceId="W"` creates a new squad with initial members and a domain.
- `squad_route workspaceId="W"` routes a task to the best squad for its domain and capabilities. The broker picks the squad and assigns the best member.
- `squad_status workspaceId="W"` returns current squad state: active members, active tasks, overall health, and last checkpoint.

## squad-parameters

- `squad_create`:
  - Required: `workspaceId`, `name`, `domain` (area of responsibility).
  - Optional: `members` (array of existing `agent_id` values), `description` (string), `coordinator_agent_id`.
  - Returns: `{squad_id, name, domain, members: [...], created_at}`.
- `squad_route`:
  - Required: `workspaceId`, `task` (task description string).
  - Optional: `domain_hint` (string), `exclude_squads` (array).
  - Returns: `{squad_id, routed_to_member: agent_id, task_id, confidence: float}`.
- `squad_status`:
  - Required: `workspaceId`.
  - Optional: `squad_id`. If omitted, lists all squads.
  - Returns: `{squad_id, name, status: "active|idle|degraded", members: [{agent_id, status}], active_tasks: N, last_activity_at}`.

## squad-example

```
# Create infra squad
squad_create workspaceId="UKAR" name="infra-squad" domain="infrastructure" description="Owns IaC, deploy, and monitoring" members=["infra-agent-001","infra-agent-002"]
# Returns: {squad_id:"sq-infra", name:"infra-squad", domain:"infrastructure", members:[...]}

# Route deploy task to the matching squad
squad_route workspaceId="UKAR" task="Apply terraform plan for workspace ICG" domain_hint="infrastructure"
# Returns: {squad_id:"sq-infra", routed_to_member:"infra-agent-001", task_id:"t-001", confidence:0.97}

# Check health of all squads
squad_status workspaceId="UKAR"
# Returns: [{squad_id:"sq-infra", status:"active", members:2, active_tasks:1}, ...]
```

## squad-errors

- `squad_create` with a duplicate `name` returns 409 `"squad already exists"`.
- `squad_route` when no squad fits the task returns 404 `"no suitable squad"`.
- `squad_route` when every member of the candidate squad is offline returns 503 `"squad unavailable"`.
- `squad_status` with an invalid `squad_id` returns 404.
- `squad_create` with no members succeeds. Add members later via `agent_register` and association.

## squad-antipatterns

- Do not create one squad per card. Squads persist for domains; cards are temporary.
- Use `squad_route` instead of `agent_route` for domains with a defined squad. Squads hold shared context that `agent_route` ignores.
- Do not poll `squad_status` in a loop. Use broker webhooks or events instead.
- A squad with `status: "degraded"` still works with some members offline. Check member health with `agent_health` before you recreate the squad.
