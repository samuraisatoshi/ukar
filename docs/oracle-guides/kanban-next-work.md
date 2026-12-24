title: "kanban.next-work - unblocked frontier of the dependency graph at CardTask granularity"
namespace: oracle
domain: tools
tags: [kanban, cardtask, next-work, wip, pull-based]
related_tools: [cardtask.dispatch, cardtask.decompose, kanban.board-wip]
search_phrases:
  - "How do I get the next safe work item in kanban?"
  - "kanban.next-work pull-based queue WIP"
  - "Unblocked frontier of the dependency graph"
  - "Which CardTask can a teammate take now?"

## kanban-next-work
This endpoint registers at **POST /tools/kanban.next-work** and delegates to `NextWorkService.NextWork`. It returns `CardTask` items with status `ready` whose parent Card is workable (`ready` or `doing`). Parent Card dependencies (`DependsOn`) and Sprint dependencies (`Sprint.DependsOn`) must finish first. It reuses `CardService.DependenciesDone` and `SprintDependenciesClosed`. All `Contract.Dependencies` at CardTask level must have status `validated`. This endpoint does not dispatch work; it only queries. It sorts results by `Card.Priority` descending (`critical` > `high` > `medium` > `low`), then `Card.ID` ascending, then `CreatedAt` ascending. It limits the result to the open slots in the `doing` column via `Board.CountInColumn`.

## kanban-next-work-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `workspace_id` | string | no | Default: `X-Ukar-Workspace` header or boot workspace. |
| `agent_name` | string | no | Filters to cards where `Card.Agent` is `""` or matches `agent_name`. Empty disables the filter. |

## kanban-next-work-example
```bash
curl -X POST http://localhost:6583/tools/kanban.next-work \
  -H "Content-Type: application/json" \
  -d '{"agent_name":"AGENTIC-BUILDER"}'
```
Response (200): returns an array of `{"task":{...CardTask...},"card_priority":"high"}`. The array is empty when no WIP slot is open or no task is unblocked.

## kanban-next-work-errors
| Condition | Status |
|---|---|
| Error while listing tasks or board | 500 |

## kanban-next-work-antipatterns
- Do not expect `next-work` to dispatch the task. It only returns the frontier. Call `cardtask.dispatch` manually.
- Do not ignore `card_priority` or treat the array order as random. The sort order is deterministic and part of the contract.
- Do not omit `agent_name` when you expect an agent filter. Without it, the endpoint returns all eligible cards.
