title: "workspace.external-path-remove: Delete an approved external filesystem path from a workspace"
namespace: oracle
domain: tools
tags: [workspace, external-path, delete, api]
related_tools: [workspace.external-path-remove]
search_phrases:
  - "How do I delete an external path from my workspace?"
  - "Revoke a previously added filesystem path for a workspace"
  - "Delete external-path association in workspace via API"

## workspace-external-path-remove
`workspace.external-path-remove` is an HTTP `POST` endpoint. It deletes an approved external filesystem path from a workspace.

Send a JSON payload with `workspaceId` and the exact `path` to delete. The Go server routes `/tools/workspace.external-path-remove` to `handleExternalPathRemove`.

## workspace-external-path-remove-parameters
- **workspaceId**
  - Type: string
  - Required: yes
  - Description: Identifier of the workspace that deletes the path.
- **path**
  - Type: string
  - Required: yes
  - Description: Absolute external filesystem path to delete from the workspace allowed list.

## workspace-external-path-remove-example
```bash
curl -X POST http://<host>/tools/workspace.external-path-remove \
  -H "Content-Type: application/json" \
  -d '{
        "workspaceId": "abc123",
        "path": "/mnt/shared/data"
      }'
```
The implementation of `handleExternalPathRemove` defines the response body and status code. The provided source does not list them explicitly.

## workspace-external-path-remove-errors
The exposed source code defines no explicit error handling. Expect generic HTTP errors: `4xx` for malformed JSON and `5xx` for internal server errors.

## workspace-external-path-remove-antipatterns
- **Do not use `GET` instead of `POST`.** The server registers only a `POST` handler. A `GET` request fails with `404` or method-not-allowed.
- **Do not omit required fields.** Both `workspaceId` and `path` are mandatory. Missing fields fail request validation, typically with `400 Bad Request`.
- **Do not send a relative or malformed path.** Send a valid absolute filesystem path. Service logic rejects invalid formats.
