title: "ado.comments-reply - Post a new comment on an Azure DevOps work item"
namespace: oracle
domain: tools
tags: [azure-devops, comments, reply, work-item]
related_tools: [ado.comments-list, ado.pr-create]
search_phrases:
  - "How do I add a comment to an Azure DevOps work item via the MCP API?"
  - "Post a reply to a work item using ado.comments-reply"
  - "What JSON payload does ado.comments-reply need?"
  - "Error handling for ado.comments-reply endpoint"

## ado-comments-reply
`ado.comments-reply` handles `POST /tools/ado.comments-reply`.
It reads a JSON payload, checks required fields, and calls `CommentsService.Reply` in Azure DevOps.
On success, it returns HTTP `201` with a JSON object confirming the work item ID.
Validation failures return HTTP `400`.
Errors from the Azure DevOps service return HTTP `422`.

## ado-comments-reply-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `org` | string | optional | Azure DevOps organization name. Defaults to the configured organization if omitted. |
| `project` | string | **yes** | Azure DevOps project that contains the work item. |
| `work_item_id` | integer (int) | **yes** | ID of the work item that receives the comment. |
| `text` | string | **yes** | Comment body (plain text or HTML). |

If a required parameter is missing, the handler returns `400 Bad Request` with `"work_item_id and text are required"`.

## ado-comments-reply-example
```bash
curl -X POST http://localhost:8080/tools/ado.comments-reply \
  -H "Content-Type: application/json" \
  -d '{
        "org": "myorg",
        "project": "myproject",
        "work_item_id": 1234,
        "text": "Looks good to me!"
      }'
```

**Expected response (HTTP `201 Created`):**

```json
{
  "work_item_id": "1234",
  "ok": true
}
```

## ado-comments-reply-errors
| Condition | HTTP Status | Response body |
|---|---|---|
| `work_item_id` is `0` or `text` is empty | `400 Bad Request` | `"work_item_id and text are required"` |
| `project` is missing (TypeScript schema check) | `400 Bad Request` | Request validation error before Go handler |
| Azure DevOps service error (permission denied, work item not found) | `422 Unprocessable Entity` | Service error string (for example, `"Forbidden"` or `"Work item not found"`) |

## ado-comments-reply-antipatterns
- Do not omit `work_item_id` or `text`. Missing either field returns HTTP `400`.
- Do not use `GET` instead of `POST`. The endpoint accepts only `POST` requests.
- Do not exceed the 16 KB body limit. The handler rejects or truncates larger payloads.
- Do not include credentials in the payload. Authentication uses a PAT in the OS keychain.
- Do not expect a full comment object in the response. The response returns only `work_item_id` and `"ok": true`.
