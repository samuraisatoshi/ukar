title: "ado.test-plan-create - Create a new Azure DevOps Test Plan for a sprint"
namespace: oracle
domain: tools
tags: [azure, devops, test-plan, sprint, test-management]
related_tools: [ado.test-suite-sync]
search_phrases:
  - "How do I create a test plan in Azure DevOps for a specific sprint?"
  - "Create Azure DevOps test plan via API with sprint name and area path"
  - "What parameters create a test plan and suite in Azure DevOps?"
  - "I need the plan_id and suite_id after creating a test plan in Azure DevOps"

## ado-test-plan-create
`ado.test-plan-create` creates a new Azure DevOps Test Plan for a sprint.
It returns `plan_id`, `suite_id`, and a direct URL to the plan in Azure DevOps.
Run this tool before you populate test cases.
Usually call `ado.test-suite-sync` next with the returned `plan_id` and `suite_id`.

## ado-test-plan-create-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `org` | string | optional | Organization identifier. Defaults to the configured agent organization if omitted. |
| `project` | string | required | Azure DevOps project name or ID for the test plan. |
| `sprint_name` | string | required | Sprint name (for example, `Sprint 1` or `SP-033`). Sets the iteration for the test plan. |
| `area_path` | string | optional | Area path inside the project (for example, `MyProject\\AgenticCoding`). Sets the area scope. |
| `iteration` | string | optional | Full iteration path (for example, `MyProject\\Sprint 1`). Overrides the iteration derived from `sprint_name`. |

## ado-test-plan-create-example
**Request payload (JSON):**

```json
{
  "org": "myorg",
  "project": "MyProject",
  "sprint_name": "Sprint 1",
  "area_path": "MyProject\\AgenticCoding",
  "iteration": "MyProject\\Sprint 1"
}
```

**Typical success response (JSON):**

```json
{
  "plan_id": 123,
  "suite_id": 456,
  "url": "https://dev.azure.com/myorg/MyProject/_testPlans/planId/123"
}
```

The response returns the numeric test plan ID, its default suite ID, and a direct URL to the plan.

## ado-test-plan-create-errors
The source code defines no custom error handling for this tool.
Expect only generic HTTP or runtime errors:
- `400 Bad Request`: Missing or invalid `project` or `sprint_name`.
- `401 Unauthorized`: Caller lacks permission to create test plans in the organization or project.
- `500 Internal Server Error`: Unexpected server failure.

## ado-test-plan-create-antipatterns
- Do not omit `project` or `sprint_name`. The schema requires both fields and rejects missing values with `400`.
- Do not pass empty strings for optional fields (`org`, `area_path`, `iteration`). Empty strings can override defaults.
- Do not pass a nonexistent `iteration` path. Azure DevOps rejects paths that do not match a valid sprint.
- Do not reuse `plan_id` without a valid `suite_id`. Always pass both IDs together to `ado.test-suite-sync`.
