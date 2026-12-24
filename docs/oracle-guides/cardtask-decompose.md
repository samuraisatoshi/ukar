title: "cardtask.decompose — decompose a Card into atomic CardTasks"
namespace: oracle
domain: tools
tags: [kanban, cardtask, decompose, satisfies-criteria]
related_tools: [cardtask.create, cardtask.dispatch, kanban.card-create]
search_phrases:
  - "How do I decompose a card into cardtasks"
  - "cardtask.decompose satisfies_criteria unit"
  - "Decompose a card into one task per delivery of the vault doc"

## cardtask-decompose
This tool runs at **POST /tools/cardtask.decompose**. It creates one CardTask for each item in `units[]`. If you omit `units`, it derives tasks automatically. Each `units[].satisfies_criteria` entry references indices in `Card.criteria`. This field is mandatory for `Origin=emergent` cards in an active sprint (`ErrMissingSatisfiesCriteria`). The endpoint enforces `X-Ukar-Workspace` and group authorization when `workspace_id` differs from the caller.

### cardtask-decompose-deliveries
Under card policy v2, omitting `units` creates one task per numbered delivery in the vault scope doc. It reads the `## Deliveries` section and assigns `<card>-T<NN>` and `<card>.Delivery<NN>`. Reruns are idempotent. They add only missing tasks. If the doc is missing, unreadable, empty, or has more than 4 deliveries, the endpoint returns HTTP `422` (`ErrNoDeliveries`). It does not fall back to criteria.

## cardtask-decompose-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `card_id` | string | yes | Parent card ID. |
| `workspace_id` | string | no | Target workspace (default: caller workspace). |
| `units` | array | no | Explicit task units. If omitted, derives from criteria (v1) or vault doc deliveries (v2). |
| `units[].type` | `aggregate` \| `class` \| `interface` | no | Default `class`. |
| `units[].name` | string | yes (per unit) | DDD module name. |
| `units[].satisfies_criteria` | int[] | conditional | Required for emergent cards in an active sprint. |

## cardtask-decompose-example
```bash
curl -X POST http://127.0.0.1:6583/tools/cardtask.decompose \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Workspace: ukar-mcp-go" \
  -d '{"card_id":"CD-1","units":[{"type":"class","name":"pkg.Thing","satisfies_criteria":[0]}]}'
```

## cardtask-decompose-errors
| Condition | Status |
|---|---|
| Missing `card_id` | 400 |
| Invalid `units[].type` | 422 |
| Emergent card in active sprint without `satisfies_criteria` | 422 (`ErrMissingSatisfiesCriteria`) |
| Unauthorized cross-workspace call | 403 |
| Card not found | 404 |
| Policy v2 doc has no usable delivery list (`ErrNoDeliveries`) | 422 |
| Vault unavailable | 500 |

## cardtask-decompose-antipatterns
- Do not assume `satisfies_criteria` is always optional. Emergent cards in an active sprint require it.
- Do not expect a duplicate error on rerun. `cardtask.decompose` is idempotent and keeps existing tasks.
- Do not expect a fallback to criteria under card policy v2. The endpoint returns `422` (`ErrNoDeliveries`) if the vault doc lacks a `Deliveries` list. Fix the doc.
