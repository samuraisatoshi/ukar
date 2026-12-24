title: "kanban.epic-pause - return an in-progress epic to backlog"
namespace: oracle
domain: tools
tags: [kanban, epic, pause, workflow]
related_tools: [kanban.epic-pause, kanban.epic-start, kanban.epic-create, kanban.epic-get, kanban.epic-complete]
search_phrases:
  - "How to pause an in-progress epic in Kanban"
  - "Which endpoint moves an epic back to backlog without deleting it"
  - "Tool to pause an epic in Kanban"

## kanban-epic-pause
`kanban.epic-pause` accepts a POST request and moves an `in_progress` epic back to `backlog`.
The operation does not complete or delete the epic.
It frees the single active progress slot (G-1) so another epic can start.
The handler calls the epic service `Pause` method and reuses ID validation from `byID`.

## kanban-epic-pause-parameters
- **id**
  - Type: string
  - Required: yes
  - Unique ID of the epic to pause. If absent, the handler returns `400 Bad Request` with `"id is required"`.

## kanban-epic-pause-example
**Request**

```
POST /tools/kanban.epic-pause HTTP/1.1
Content-Type: application/json

{
  "id": "EPIC-42"
}
```

**Expected response (success)**

```
HTTP/1.1 200 OK
Content-Type: application/json

true
```

*Note*: `true` confirms success. The exact body depends on `byID`, but the API always returns valid JSON.

## kanban-epic-pause-errors
- **400 Bad Request**: `id` is absent or empty. Message: `"id is required"`.
- **Kanban domain error**: error from `epicSvc.Pause` (for example, unknown epic or invalid state). `kanbanErr(err)` selects the HTTP status, typically `404 Not Found` or `409 Conflict`.
- **500 Internal Server Error**: unexpected internal failure during request processing.

## kanban-epic-pause-antipatterns
- Do not use GET or another HTTP verb. The endpoint accepts POST only. Other verbs return `404 Not Found`.
- Do not send extra payload fields. The handler reads only `id` and ignores all other fields.
- Do not pause an epic that is already in `backlog`. The service returns a state error. Use this tool only for `in_progress` epics.
- Do not leave out the `Content-Type: application/json` header. JSON decoding fails and the handler rejects the request.
