title: "ado.comments-list — List comments on an Azure DevOps work item"
namespace: oracle
domain: tools
tags: [azure, devops, comments, work_item, list, api, http]
related_tools: []
search_phrases:
  - "How can I list comments on a Azure DevOps work item?"
  - "Get Azure DevOps work item comments newer than a given ID"
  - "Fetch all comments for a specific work item in ADO"
  - "Retrieve ADO work item comments via HTTP API"

## ado-comments-list
**Overview**  
`ado.comments-list` is an HTTP POST endpoint exposed at `/tools/ado.comments-list`.  
It receives a JSON payload, forwards the request to the Azure DevOps *CommentsService* and returns the list of comments for a given work item.  
The handler limits the request body to 8 KiB, decodes the JSON, validates that `work_item_id` is present, then calls `h.comments.List`. The service’s result is returned with HTTP 200.  

## ado-comments-list-parameters
| Parameter | Type | Required? | Behaviour if missing / invalid |
|-----------|------|-----------|--------------------------------|
| `org` | string | optional | If omitted the empty string (`""`) is passed to the service. |
| `project` | string | not validated by handler (treated as required by the underlying service) | If omitted an empty string is passed; the handler does **not** reject it. |
| `work_item_id` | integer (int) | **required** (must be non‑zero) | When `0` the handler returns **HTTP 400 Bad Request** with message `"work_item_id is required"`. |
| `since_id` | integer (int) | optional | If omitted defaults to `0`; the service will return comments with an ID greater than this value. |

## ado-comments-list-example
```bash
curl -X POST http://localhost/tools/ado.comments-list \
  -H "Content-Type: application/json" \
  -d '{
        "org": "my-org",
        "project": "my-project",
        "work_item_id": 42,
        "since_id": 100
      }'
```

**Typical successful response (HTTP 200)**  
```json
[
  {
    "id": 101,
    "author": "alice@example.com",
    "timestamp": "2024-07-15T13:45:00Z",
    "body": "Fixed the typo."
  },
  {
    "id": 102,
    "author": "bob@example.com",
    "timestamp": "2024-07-16T09:10:30Z",
    "body": "Added unit tests."
  }
]
```
*(The exact shape of each comment object is defined by the `CommentsService` and is forwarded unchanged.)*

## ado-comments-list-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `work_item_id` is `0` or missing | 400 Bad Request | `"work_item_id is required"` |
| Underlying `CommentsService.List` returns an error | 422 Unprocessable Entity | The error string returned by the service (e.g., `"work item not found"`). |
| JSON payload cannot be decoded (malformed JSON, wrong types) | 400 Bad Request (issued by `httputil.DecodeJSON`) | Generic decode error response (implementation‑defined). |
| Request body exceeds 8 KiB limit | 413 Payload Too Large (issued by `http.MaxBytesReader`) | The connection is closed by the server. |

## ado-comments-list-antipatterns
- **Omitting `work_item_id`.** The endpoint will reject the call with *400*; always provide a non‑zero ID.  
- **Using GET instead of POST.** The router registers only a POST handler; other methods result in *404 Not Found*.  
- **Sending a body larger than 8 KiB.** The request is terminated early by `http.MaxBytesReader`.  
- **Providing non‑integer values for `work_item_id` or `since_id`.** Decoding will fail, leading to a *400* before validation.  
- **Assuming the response always contains a `"comments"` field.** The handler returns whatever the `CommentsService` yields; the structure is not wrapped.  

<!-- Source: /Users/alice/Documents/DevLabs/typescript/ukar/internal/infra/httpapi/iac/adosync.go, /Users/alice/Documents/DevLabs/typescript/ukar/ukar-mcp/src/tools/adosync.ts -->