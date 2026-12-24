title: "kanban agent-profile workflow - how epic and card context inheritance works"
namespace: oracle
domain: workflows
tags: [kanban, agent-profile, epic, card, workflow, context, ownership, domain-agent]
related_tools: [kanban.agent-profile-epic-set, kanban.agent-profile-card-set, kanban.agent-profile-resolve, kanban.agent-context-resolve, agent_register, agent_launch-domain, agent_spawn]
search_phrases:
  - "How to make an agent manage an epic or domain in Ukar"
  - "Difference between agent.register and kanban.agent-profile-epic-set"
  - "How epic and card profile merge works in Ukar"
  - "Why skills appear twice in agent-profile-resolve"
  - "Automatic agent ownership or routing by epic or card in Ukar"
  - "How a new agent gets context for a card in progress"
  - "Difference between agent-profile-epic-set and domain-agent"
  - "Options to assign a specialist agent to a domain in Ukar"

## kanban-agent-profile-workflow
Ukar has three separate agent primitives. Do not confuse them.

1. `agent.register`, `agent.update`, and `agent.activate` (see `agent-lifecycle`) create an `AgentProfile`. This is a reusable persona (role, model, capabilities, systemPrompt) for `agent.spawn` and `task.submit`. It has no link to any epic or card.
2. `kanban.agent-profile-epic-set`, `kanban.agent-profile-card-set`, `kanban.agent-profile-resolve`, and `kanban.agent-context-resolve` store working context (`skills`, `learnings`, `dos`, `donts`) on an epic or card. Any agent can call `resolve` or `context-resolve` to read this context.
3. Domain-agents (`agent_register` with `agent_launch-domain` or `agent_spawn`, see `[[domain-agents]]`) are active specialist personas for a governance domain. You can start them on demand.

Ukar has no formal owner concept that routes work to a specific agent. Use the `agent` field on a card (`kanban.card-assign`) for assignment.
The first two primitives share lessons and conventions with new agents. The third primitive delegates domain work to a live specialist persona.

## kanban-agent-profile-workflow-epic-baseline
Step 1: Set the epic baseline once when the epic starts. Include only rules that apply to all cards in the epic.

```bash
curl -X POST http://localhost:6583/tools/kanban.agent-profile-epic-set \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: UKAR" \
  -d '{
        "epic_id": "EP-059",
        "skills": ["bash", "cross-platform packaging"],
        "learnings": ["vendor/ can be stale - always pass -mod=mod on build"],
        "dos": ["validate on macOS, Linux, and Windows before closing installer cards"],
        "donts": ["assume Docker or Podman exists in native installs"]
      }'
```

The endpoint returns `true` (HTTP 200).
`epic-set` replaces the full epic profile (`ProfileService.UpsertEpicProfile` in `internal/app/agentcontext/profile_service.go`). It does not merge with existing values.
If you send a shorter list, the call deletes items that you leave out.

## kanban-agent-profile-workflow-card-override
Step 2: Add extra context to one card without changing the epic profile.

```bash
curl -X POST http://localhost:6583/tools/kanban.agent-profile-card-set \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: UKAR" \
  -d '{
        "card_id": "CD-INSTALL-CONTAINER-SUPPORT",
        "skills": ["bash", "Dockerfile", "podman-compose"],
        "learnings": ["vaultgit needs git in the image and VAULT_BASE_PATH inside a git working tree"],
        "dos": [],
        "donts": []
      }'
```

Call `kanban.agent-profile-resolve` for that card:

```bash
curl -X POST http://localhost:6583/tools/kanban.agent-profile-resolve \
  -H "Content-Type: application/json" \
  -d '{"card_id": "CD-INSTALL-CONTAINER-SUPPORT"}'
```

Response (HTTP 200). Notice that `"bash"` appears twice:

```json
{
  "skills": ["bash", "cross-platform packaging", "bash", "Dockerfile", "podman-compose"],
  "learnings": ["vendor/ can be stale - always pass -mod=mod on build", "vaultgit needs git in the image and VAULT_BASE_PATH inside a git working tree"],
  "dos": ["validate on macOS, Linux, and Windows before closing installer cards"],
  "donts": ["assume Docker or Podman exists in native installs"]
}
```

`Resolve()` (`internal/app/agentcontext/profile_service.go`) concatenates each field in order: epic first, then card. It does not delete duplicates.
If you repeat an epic item inside the card, the response lists that item twice.
Each `Resolve` call reads the card `EpicID` live with `kanban.CardReader.GetCard`. It never caches `EpicID` inside the profile.
If you move a card to another epic with `kanban.card-assign-epic`, the next resolve returns the new epic profile.

## kanban-agent-profile-workflow-context-resolve
Step 3: Call `kanban.agent-context-resolve` when an agent starts work on a card.
This single request returns the merged profile and the card artifact list (`kanban.card-artifact-list`).

```bash
curl -X POST http://localhost:6583/tools/kanban.agent-context-resolve \
  -H "Content-Type: application/json" \
  -d '{"kind": "card", "card_id": "CD-INSTALL-CONTAINER-SUPPORT"}'
```

```json
{
  "kind": "card",
  "profile": {
    "skills": ["bash", "cross-platform packaging", "bash", "Dockerfile", "podman-compose"],
    "learnings": ["..."], "dos": ["..."], "donts": ["..."]
  },
  "artifacts": ["packaging/docker/Dockerfile", "packaging/docker/docker-compose.yml"]
}
```

For `kind="epic"`, `profile` contains the raw output of `GetEpicProfile` with no card merge.
For `kind="epic"`, `artifacts` is always `[]`. The artifact ledger tracks cards only, not epics.
The three fields (`kind`, `profile`, `artifacts`) always stay nested, even when `artifacts` is empty.
A card with no card profile still resolves. `GetCardProfile` and `GetEpicProfile` return an empty profile and ignore `domain.ErrNotFound`.

## kanban-agent-profile-workflow-resource-template
The TypeScript `ukar-mcp` layer exposes the same data as a native MCP ResourceTemplate: `ukar://{workspace_id}/agent-context/{epic,card}/{id}`.
An agent can read this resource with `ReadMcpResourceTool` instead of calling the HTTP tool.
The content matches `kanban.agent-context-resolve`. Only the transport differs.

## kanban-agent-profile-workflow-domain-agent-primitive
Use a domain-agent (see `[[domain-agents]]`) when you need an active specialist persona, not only passive context.
You create a domain-agent as an `AgentProfile` with `agent_register`.
Its `systemPrompt` joins four parts in a fixed order:

- Domain persona
- Canonical guardrails
- Exact copy of the `## Authority` section from the domain `*-governance-ukar.md` skill
- Memory protocol with `tags=["domain:<name>"]` (never a session or instance)

Minimal example for a billing domain:

```
agent_register id="billing-governance-agent" role="specialist" modelPrimary="claude-sonnet-4-6" allowedTools=["billing_*","rag_oracle-search","context_note-add","context_search"] systemPrompt="<persona+guardrails+Authority+Guardrails+memory protocol>"
agent_activate id="billing-governance-agent"
agent_spawn agent_id="billing-governance-agent"
```

`epic-set` and `card-set` store passive data. A caller reads it only with `resolve`.
A domain-agent is an active persona. Start it with `agent_spawn`, or run it with `agent_launch-domain` and `ClaudeAgentProcessSupervisor` (headless `claude --background`).
This does not give automatic ownership:

- `agent_launch-domain` limits concurrent launches to 5 (SEC-031).
- `SpawnForCapability` does not connect to the real supervisor by default (`CD-A2A-SPAWN-WIRING` is open).
- For reliable runs, pass the profile `systemPrompt` to the Claude Code Agent tool as a brief. Do not rely only on async handoff or tasks.

The three primitives stay independent. Combine them manually. None gives automatic ownership or routing.

## kanban-agent-profile-workflow-not-ownership
Setting an epic or card profile does not assign the item to an agent.
It does not block other agents from taking the item.
It does not send notifications or route work.
It is only a context cache. An agent must call `resolve` or `context-resolve` to read it.
No session-start hook and no `kanban.card-move` hook reads this profile automatically.
To manage an epic or domain in Ukar, combine three independent primitives manually:

1. `kanban.card-assign` or `kanban.card-assign-epic` to track who works on the item now.
2. Epic and card profiles to store shared working context.
3. `AgentProfile` (`agent.register`) to run a dedicated domain persona.

## kanban-agent-profile-workflow-antipatterns
- Do not confuse profile tools with `agent.register`. `agent.register` creates a persona with no epic or card link. These four tools store context on an epic or card with no persona.
- Do not repeat an epic item inside a card profile. `Resolve()` does not delete duplicates.
- Do not expect `epic-set` or `card-set` to merge. Both replace the full list for that level. Read the current profile first (`agent-profile-resolve` or `agent-context-resolve` with `kind=epic`). Then send the complete list.
- Do not assume a profile assigns a card to an agent. None of the four tools updates the card `agent` field or routing. Call `kanban.card-assign` separately.
- Do not expect new agents to inherit context automatically. Nothing calls `resolve` or `context-resolve` automatically. An agent must call them explicitly.

<!-- Provenance: internal/app/agentcontext/profile_service.go, internal/infra/httpapi/kanban/agent_profile.go, internal/infra/httpapi/kanban/agent_context_resource.go -->
