title: "kanban.sprint-fork - endpoint to fork a Kanban sprint"
namespace: oracle
domain: tools
tags: [kanban, sprint, fork, http, api]
related_tools: [kanban.sprint-create, kanban.sprint-swap, kanban.sprint-replan]
search_phrases:
  - "How do I protect in-flight cards when I open an emergency sprint?"
  - "kanban.sprint-fork clone sprint planning emergency"
  - "How do I fork a sprint without closing the active sprint?"
  - "P0 sprint without losing work in progress"

## kanban-sprint-fork
This endpoint registers at **POST /tools/kanban.sprint-fork** and delegates to `SprintService.Fork`. It splits one active sprint into three sprints. The original sprint (`sprint_id`) stays `active` and keeps in-flight cards (`doing`, `review`, `tested`, `blocked`). A clone sprint (`clone_id`, status `planning`) receives unstarted cards (`backlog`, `grooming`, `ready`). An emergency sprint (`emergency_id`, status `planning`, no `depends_on`) goes to the front of the queue. The clone sprint sets `depends_on=[emergency_id]` and reuses `SprintService.DependsOn` with cycle checking. Cards with status `done` or `discarded` do not change.

## kanban-sprint-fork-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `sprint_id` | string | yes | Active sprint to split. |
| `clone_id` | string | yes | New ID for the clone sprint. It must not match an existing sprint. |
| `clone_goal` | string | yes | Goal for the clone sprint. |
| `emergency_id` | string | yes | New ID for the emergency sprint. |
| `emergency_goal` | string | yes | Goal for the emergency sprint. |

## kanban-sprint-fork-example
```bash
curl -X POST http://localhost:6583/tools/kanban.sprint-fork \
  -H "Content-Type: application/json" \
  -d '{"sprint_id":"SP-1","clone_id":"SP-1-CLONE","clone_goal":"finish planned work","emergency_id":"SP-1-EMERGENCY","emergency_goal":"fix prod P0"}'
```
Response (200): `{"sprint_id":"SP-1","clone_id":"SP-1-CLONE","emergency_id":"SP-1-EMERGENCY","in_flight":["CD-1","CD-2"],"migrated":["CD-3","CD-4"]}`

## kanban-sprint-fork-errors
| Condition | Status |
|---|---|
| Missing `sprint_id`, `clone_id`, or `emergency_id` | 400 |
| `sprint_id` does not exist | 404 |
| `sprint_id` is not `active` | 422 (`ErrInvalidTransition`) |
| Empty `clone_goal` or `emergency_goal` | 422 (`ErrSprintGoalRequired`) |
| `clone_id` or `emergency_id` already exists | 409 (`ErrSprintAlreadyExists`) |

## kanban-sprint-fork-antipatterns
- Do not use `sprint-fork` at the normal end of a time-box. Use `sprint-replan` instead to close the sprint and carry unfinished work forward.
- Do not expect `sprint_id` to close. It stays `active` by design.
- Do not reuse an existing sprint ID for `clone_id` or `emergency_id`. Supply new IDs because there is no auto-generator.
