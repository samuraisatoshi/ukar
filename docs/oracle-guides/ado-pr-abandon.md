title: "ado.pr-abandon - Abandon (close without merge) an Azure DevOps Pull Request"
namespace: oracle
domain: tools
tags: [azure devops, pull request, abandon, ado, pr]
related_tools: []
search_phrases:
  - "How do I abandon a pull request in Azure DevOps via API?"
  - "Close a PR without merge using ado.pr-abandon"
  - "What payload do I send to abandon a PR in Azure DevOps?"

## ado-pr-abandon
`ado.pr-abandon` handles `POST /tools/ado.pr-abandon`.
It reads a JSON payload that identifies a pull request and marks it as abandoned (closed without merge).
The handler calls `PRService.AbandonPR` in the Azure DevOps layer.
On success, it returns HTTP `200` with the PR object from Azure DevOps.
Validation failures return HTTP `400`.
Service failures return HTTP `422`.

## ado-pr-abandon-parameters
- `org` (string, optional): Azure DevOps organization. The handler does not validate this field.
- `project` (string, optional): Azure DevOps project. The handler does not validate this field.
- `repository` (string, required): Repository name that contains the PR. An empty or missing value returns `400`.
- `pull_request_id` (integer, required): Numeric ID of the pull request to abandon. A zero or missing value returns `400`.

If a required parameter is missing, the handler returns:
- Status: `400 Bad Request`
- Message: `"repository and pull_request_id are required"`

## ado-pr-abandon-example
**Request:**

```http
POST /tools/ado.pr-abandon HTTP/1.1
Host: example.com
Content-Type: application/json
Content-Length: 123

{
  "org": "my-org",
  "project": "my-project",
  "repository": "my-repo",
  "pull_request_id": 42
}
```

**Success response (`200 OK`, simplified PR object):**

```json
{
  "id": 42,
  "status": "abandoned",
  "title": "Feature X",
  "sourceRefName": "refs/heads/feature-x",
  "targetRefName": "refs/heads/main"
}
```

**Error response for missing parameters (`400 Bad Request`):**

```json
{
  "error": "repository and pull_request_id are required"
}
```

**Error response for internal service failure (`422 Unprocessable Entity`):**

```json
{
  "error": "failed to abandon PR: <service error message>"
}
```

## ado-pr-abandon-errors
| Condition | HTTP Status | Message |
|---|---|---|
| `repository` is empty or `pull_request_id` is `0` | `400 Bad Request` | `"repository and pull_request_id are required"` |
| Azure DevOps service failure (`AbandonPR` returns an error) | `422 Unprocessable Entity` | Service error string (`err.Error()`) |

## ado-pr-abandon-antipatterns
- Do not omit `repository` or `pull_request_id`. The handler returns `400` and does not guess values.
- Do not send `pull_request_id` as a string. `httputil.DecodeJSON` fails to decode it as `int` and returns `400`.
- Do not use `GET` or other HTTP methods. The route accepts only `POST`.
- Do not send unknown fields. The handler ignores extra fields without returning an error.
- Do not exceed the 8 KB body limit. `MaxBytesReader` stops larger reads before validation runs.
