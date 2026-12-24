title: "ado.pr-list - List Pull Requests in a repository with optional filters"
namespace: oracle
domain: tools
tags: [azure devops, pull request, listing, api]
related_tools: []
search_phrases:
  - "How do I list Azure DevOps pull requests for a repository?"
  - "Show me all active PRs in a repo using the ado.pr-list tool"
  - "Get pull requests by status or ID from Azure DevOps via MCP"

## ado-pr-list
`ado.pr-list` lists pull requests for an Azure DevOps repository via `POST /tools/ado.pr-list`.
The handler enforces an 8 KB body limit and decodes the JSON into `azuredevops.PRListReq`.
It checks that `repository` is present, then calls `h.pr.ListPRs`.
On success, it returns HTTP `200` with this JSON shape:

```json
{
  "pull_requests": [ /* array of PR objects */ ],
  "total": <number of PRs returned>
}
```

If the underlying service fails, the handler returns the error message with HTTP `422`.

## ado-pr-list-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `org` | string | optional | Azure DevOps organization name. |
| `project` | string | required | Azure DevOps project that contains the repository. |
| `repository` | string | **required** | Repository identifier. Missing value returns `400`. |
| `status` | enum (`"active"`, `"abandoned"`, `"completed"`, `"all"`) | optional | PR status filter. Defaults to `"active"` if omitted. |
| `pull_request_id` | integer | optional | Returns the single PR matching this ID instead of a list. |
| `top` | integer (`1`-`100`) | optional | Maximum number of PRs to return. Defaults to `25` if omitted. |

Note: The Go handler checks only `repository`.
The handler forwards all other fields to the service layer.
The service implementation and TypeScript schema define their defaults and validation.

## ado-pr-list-example
```bash
curl -X POST http://localhost:8080/tools/ado.pr-list \
  -H "Content-Type: application/json" \
  -d '{
        "org": "my-org",
        "project": "my-project",
        "repository": "my-repo",
        "status": "active",
        "top": 10
      }'
```

**Expected response (HTTP `200`):**

```json
{
  "pull_requests": [
    {
      "id": 123,
      "title": "Add new feature",
      "status": "active",
      "sourceBranch": "feature/new",
      "targetBranch": "main"
    }
  ],
  "total": 10
}
```

Request without `repository`:

```bash
curl -X POST http://localhost:8080/tools/ado.pr-list -H "Content-Type: application/json" -d '{}'
```

**Response (HTTP `400`):**

```json
{
  "error": "repository is required"
}
```

**Service error response (HTTP `422`, for example when the repository does not exist):**

```json
{
  "error": "repository \"my-repo\" not found in project \"my-project\""
}
```

## ado-pr-list-errors
| Condition | HTTP Status | Message |
|---|---|---|
| Missing `repository` field | `400 Bad Request` | `"repository is required"` |
| `httputil.DecodeJSON` fails (malformed JSON or body > 8 KB) | `400 Bad Request` | Decoder error message |
| Underlying `ListPRs` service returns an error | `422 Unprocessable Entity` | Error string from service |

## ado-pr-list-antipatterns
- Do not omit `repository`. Missing `repository` returns `400`.
- Do not exceed the 8 KB body limit. `DecodeJSON` rejects larger payloads.
- Do not expect a single PR object when you omit `pull_request_id`. Pass `pull_request_id` to fetch one PR.
- Do not send an unsupported `status` value. The TypeScript schema rejects invalid values before Go runs.
- Do not set `top` above `100`. Input validation rejects values greater than `100`.
