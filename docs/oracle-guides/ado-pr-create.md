title: "ado.pr-create - Create a Pull Request in Azure Repos"
namespace: oracle
domain: tools
tags: [azure, devops, pull-request, ado, pr-create]
related_tools: [ado.pr-list, ado.pr-abandon, ado.pr-merge, ado.pr-approve, ado.comments-reply, ado.board-setup]
search_phrases:
  - "how to create a pull request in Azure DevOps"
  - "api to create a PR in Azure Repos"
  - "ado.pr-create endpoint example"
  - "error creating pull request with ado tool"

## ado-pr-create
`POST /tools/ado.pr-create` accepts a JSON payload and creates a pull request in Azure Repos.
`handlePRCreate` enforces a 32 KB body limit and decodes the JSON into `azuredevops.PRCreateReq`.
It checks that `title`, `source_branch`, and `target_branch` are present.
If validation fails, it returns `400 Bad Request`.
If validation passes, it calls `PRService.CreatePR`.
Service errors return `422 Unprocessable Entity`.
On success, it returns `201 Created` with the PR object from Azure DevOps.

## ado-pr-create-parameters
| Name | Type | Required | Note |
|---|---|---|---|
| `org` | string | optional | Azure DevOps organization identifier. |
| `project` | string | **yes** (implicit in `PRCreateReq`) | Azure DevOps project name. |
| `repository` | string | **yes** (implicit) | Repository name for the new PR. |
| `title` | string | **yes** | Pull request title. |
| `description` | string | optional | Detailed description for the pull request. |
| `source_branch` | string | **yes** | Source branch name (for example, `dev`). |
| `target_branch` | string | **yes** | Target branch name (for example, `staging`). |
| `work_item_ids` | array<number> | optional | Azure work item IDs to link to the PR. |
| `reviewers` | array<string> | optional | Email addresses of reviewers. |

Note: Go validation checks only `title`, `source_branch`, and `target_branch`.
The underlying service accepts the remaining fields.

## ado-pr-create-example
```bash
curl -X POST http://localhost:8080/tools/ado.pr-create \
  -H "Content-Type: application/json" \
  -d '{
    "org": "my-org",
    "project": "my-project",
    "repository": "my-repo",
    "title": "Add new feature X",
    "description": "Implements feature X with tests",
    "source_branch": "feature/x",
    "target_branch": "main",
    "work_item_ids": [123, 124],
    "reviewers": ["alice@example.com","bob@example.com"]
}'
```

**Expected response (success - `201 Created`):**

```json
{
  "id": 42,
  "url": "https://dev.azure.com/my-org/my-project/_git/my-repo/pullrequest/42",
  "status": "active",
  "...": "other fields returned by Azure DevOps"
}
```

**Expected response (error - `400 Bad Request`):**

```json
{
  "error": "title, source_branch, and target_branch are required"
}
```

**Expected response (error - `422 Unprocessable Entity`):**

```json
{
  "error": "error message returned by PRService"
}
```

## ado-pr-create-errors
| Condition | HTTP Status | Message |
|---|---|---|
| Missing `title`, `source_branch`, or `target_branch` | `400 Bad Request` | `"title, source_branch, and target_branch are required"` |
| `PRService.CreatePR` error (validation or permission failure) | `422 Unprocessable Entity` | Specific error message from Azure DevOps |
| Payload larger than 32 KB (`MaxBytesReader` limit) | `413 Payload Too Large` (implicit) | Server closes the read and returns a size-limit error |

## ado-pr-create-antipatterns
- Do not omit `title`, `source_branch`, or `target_branch`. Missing fields return `400 Bad Request`.
- Do not send a body larger than 32 KB. `MaxBytesReader` stops the read before validation runs.
- Do not use HTTP methods other than `POST`. Other methods return `404` or `405`.
- Do not include credentials in the payload. Authentication uses a PAT in the OS keychain.
- Do not use wrong field names such as `sourceBranch` instead of `source_branch`. JSON decoding fails and returns `400 Bad Request`.
