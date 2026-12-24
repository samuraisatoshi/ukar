title: "ado.board-setup — Configure Azure DevOps board UKAR columns"
namespace: oracle
domain: tools
tags: [azure devops, board, setup, ukar, kanban]
related_tools: []
search_phrases:
  - "How do I set up UKAR columns on an Azure DevOps board?"
  - "Add Formal Spec column to Azure DevOps board via API"
  - "Preview board column changes without applying them in Azure DevOps"
  - "Configure default kanban columns for a team in Azure DevOps"

## ado-board-setup
The `ado.board-setup` tool configures an Azure DevOps board with the predefined UKAR kanban pipeline columns. It creates (or updates) the columns in the order : Backlog → Grooming → Ready → Doing → Review → Blocked → Tested → Done.  
Optional flags allow insertion of a **Formal Spec** column after Grooming and a dry‑run mode that returns the planned changes without persisting them. The handler invokes `h.board.SetupUkarColumns` and returns a textual result message.

## ado-board-setup-parameters
| Name                | Type    | Required | Default | Description |
|---------------------|---------|----------|----------|-------------|
| `project`           | string  | yes      | –        | Azure DevOps project identifier. |
| `team`               | string  | yes      | –        | Azure DevOps team name (e.g., “IA Team”). |
| `include_formal_spec`| boolean | no       | false    | If true, inserts a “Formal Spec” column after Grooming. |
| `dry_run`           | boolean | no       | false    | If true, returns a preview of the column layout without applying it. |

## ado-board-setup-example
```bash
curl -X POST http://localhost:8080/tools/ado.board-setup \
  -H "Content-Type: application/json" \
  -d '{
        "project": "MyProject",
        "team": "IA Team",
        "include_formal_spec": true,
        "dry_run": false
      }'
```

**Expected success response (HTTP 200)**  

```json
{
  "result": "UKAR columns configured successfully."
}
```

**Dry‑run example** (same request with `"dry_run": true`) returns a message describing the planned changes instead of applying them.

## ado-board-setup-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `project` or `team` missing or empty | 400 Bad Request | `"project and team are required"` |
| Underlying board service returns an error | 422 Unprocessable Entity | The error string returned by `SetupUkarColumns`. |

## ado-board-setup-antipatterns
- **Using GET or any method other than POST** – the endpoint is registered for `POST /tools/ado.board-setup`; other methods are not handled.  
- **Omitting required fields (`project` or `team`)** – results in a 400 error; always provide both.  
- **Supplying unknown JSON keys** – they are ignored by the decoder and have no effect.  
- **Expecting a different response shape** – the tool always returns a JSON object with a single `result` string on success; any other format is incorrect.  

<!-- Source: /Users/alice/Documents/DevLabs/typescript/ukar/internal/infra/httpapi/iac/adosync.go, /Users/alice/Documents/DevLabs/typescript/ukar/ukar-mcp/src/tools/adosync.ts -->