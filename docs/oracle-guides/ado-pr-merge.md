title: "ado.pr-merge - Complete a Pull Request merge"
namespace: oracle
domain: tools
tags: [azure, devops, pull-request, merge, ado]
related_tools: []
search_phrases:
  - "How do I merge an Azure DevOps pull request via HTTP API?"
  - "Merge a PR in ADO using the ado.pr-merge tool"
  - "What payload does ado.pr-merge need to complete a pull request merge?"
  - "Merge strategy options for ado.pr-merge endpoint"

## ado-pr-merge
`ado.pr-merge` merges an Azure DevOps pull request via `POST /tools/ado.pr-merge`.
It reads a JSON payload with the target repository, pull request ID, and optional merge settings.
The handler checks that `repository` and `pull_request_id` are present.
It then calls `PRService.MergePR` and returns the merged PR object or an error as JSON.

## ado-pr-merge-parameters
| Parameter | Type | Required | Default if omitted |
|---|---|---|---|
| `org` | string | optional | - |
| `project` | string | required | - |
| `repository` | string | required | - |
| `pull_request_id` | integer (int) | required | - |
| `merge_strategy` | enum: `"squash"`, `"rebase"`, `"rebaseMerge"`, `"noFastForward"` | optional | `"squash"` |
| `commit_message` | string | optional | - |
| `delete_source_branch` | boolean | optional | `false` |

## ado-pr-merge-example
```bash
curl -X POST http://localhost:8080/tools/ado.pr-merge \
  -H "Content-Type: application/json" \
  -d '{
        "org": "my-org",
        "project": "my-project",
        "repository": "my-repo",
        "pull_request_id": 42,
        "merge_strategy": "squash",
        "commit_message": "Merge PR #42 into main",
        "delete_source_branch": true
      }'
```

**Expected response (HTTP `200`):**

The exact shape depends on the Azure DevOps SDK.
It returns a JSON object representing the merged pull request:

```json
{
  "pullRequestId": 42,
  "status": "completed",
  "mergeResult": {
    "mergeId": "abc123",
    "mergeCommitId": "def456"
  }
}
```

## ado-pr-merge-errors
| Condition | HTTP Status | Message (example) |
|---|---|---|
| Missing `repository` or `pull_request_id` | `400 Bad Request` | `"repository and pull_request_id are required"` |
| Malformed JSON body | `400 Bad Request` | Error from `DecodeJSON` |
| `MergePR` returns an error (PR not found, conflict, permission issue) | `422 Unprocessable Entity` | Error string from service |

## ado-pr-merge-antipatterns
- Do not omit `repository` or `pull_request_id`. Missing either field returns HTTP `400`.
- Do not use `GET` instead of `POST`. The router accepts only `POST /tools/ado.pr-merge`.
- Do not pass an unsupported `merge_strategy`. `MergePR` rejects invalid values and returns HTTP `422`.
- Do not assume `org` or `project` changes the merge call. The Go handler ignores both fields when calling `MergePR`.
- Do not exceed the 16 KB body limit. `http.MaxBytesReader` truncates larger bodies or fails the read.
