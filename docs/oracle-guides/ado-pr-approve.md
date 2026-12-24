title: "ado.pr-approve - Set a reviewer vote on a Pull Request"
namespace: oracle
domain: tools
tags: [azure-devops, pull-request, approve, vote, reviewer]
related_tools: []
search_phrases:
  - "How do I approve an Azure DevOps PR via HTTP API?"
  - "Set a reviewer vote on a pull request in Azure DevOps"
  - "Approve a PR programmatically with ado.pr-approve"
  - "Vote on a pull request using the ado.pr-approve tool"

## ado-pr-approve
`ado.pr-approve` handles `POST /tools/ado.pr-approve` and records a reviewer vote on an Azure DevOps pull request.
The handler reads a JSON payload with organization, project, repository, pull request ID, reviewer email, and vote value.
After validation passes, it calls `azuredevops.PRService.SetReviewerVote`.
On success, it returns HTTP `200` with a short message and the pull request ID.

## ado-pr-approve-parameters
| Parameter | Type | Required | Notes |
|---|---|---|---|
| `org` | string | optional | Azure DevOps organization. The handler does not validate this field. |
| `project` | string | required | Azure DevOps project. The TypeScript schema requires it, though the Go handler does not check it. |
| `repository` | string | required | Repository name that contains the PR. |
| `pull_request_id` | integer | required | Numeric identifier of the pull request. |
| `reviewer_email` | string | required | Email address of the reviewer for the vote. |
| `vote` | integer | required | Allowed values: `10`, `5`, `0`, `-5`, `-10` (Approved, Approved with suggestions, No vote, Waiting for author, Rejected). |

## ado-pr-approve-example
```bash
curl -X POST http://localhost:8080/tools/ado.pr-approve \
  -H "Content-Type: application/json" \
  -d '{
        "org": "myorg",
        "project": "myproject",
        "repository": "myrepo",
        "pull_request_id": 42,
        "reviewer_email": "lead@example.com",
        "vote": 10
      }'
```

**Expected success response (HTTP `200`):**

```json
{
  "message": "Vote recorded successfully",
  "pull_request_id": "42"
}
```

## ado-pr-approve-errors
| Condition | HTTP Status | Message |
|---|---|---|
| Missing `repository`, `pull_request_id`, or `reviewer_email` (empty or zero) | `400 Bad Request` | `"repository, pull_request_id, and reviewer_email are required"` |
| `azuredevops.PRService.SetReviewerVote` returns an error | `422 Unprocessable Entity` | Service error string (for example, `"reviewer not found"`) |
| Malformed JSON payload | `400 Bad Request` | Error from `httputil.DecodeJSON` |

## ado-pr-approve-antipatterns
- Do not omit required fields. Missing `repository`, `pull_request_id`, or `reviewer_email` returns HTTP `400`.
- Do not send a non-integer or unsupported `vote` value. The TypeScript schema rejects invalid values before the request reaches Go.
- Do not use `GET` or other HTTP methods. The router accepts only `POST` and returns `404` or `405` for other methods.
- Do not exceed the 8 KB body limit. The handler truncates larger payloads and fails JSON decoding.
