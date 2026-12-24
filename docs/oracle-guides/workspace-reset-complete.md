title: "workspace.reset-complete - Phase 2: validate reset token and hard-reset the workspace"
namespace: oracle
domain: tools
tags: [workspace, reset, token, dry-run, git, http]
related_tools: [workspace.reset-complete, workspace.reset-with-backup]
search_phrases:
  - "How do I permanently reset a workspace after creating a backup?"
  - "I have a reset token, how can I apply it to a workspace?"
  - "Can I preview a workspace reset without actually running git reset?"

## workspace-reset-complete
### Overview
`workspace.reset-complete` is phase 2 of a two-step destructive workspace reset. First, `workspace.reset-with-backup` pushes a backup branch and returns a `reset_token`. This endpoint validates the token (5-minute TTL) and optionally runs a dry run.

When `dry_run` is `false` or omitted, the handler runs `git -C <workspace_root> reset --hard HEAD`. It rejects the request unless `workspace_root` matches the registered workspace from the backup phase.

The handler performs these steps:
1. Decodes the JSON payload.
2. Checks that `reset_token` and `workspace_root` are present.
3. Reads the token from an in-memory `sync.Map`.
4. Checks token expiration (5-minute TTL).
5. Validates `workspace_root` against the workspace registry and matches the token workspace ID.
6. If `dry_run=true`, returns a preview without running Git.
7. Otherwise runs `git reset --hard HEAD` in `workspace_root`.
8. Deletes the token after a successful reset.

## workspace-reset-complete-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `reset_token` | string | Yes | Non-empty token returned by `workspace.reset-with-backup`. |
| `workspace_root` | string | Yes | Absolute workspace path. Must match the workspace from the backup phase. |
| `dry_run` | boolean | No (default `false`) | If `true`, reports what the reset targets without running Git. |

### Missing or invalid values
- Missing `reset_token`: HTTP `400`, `"reset_token is required"`.
- Missing `workspace_root`: HTTP `400`, `"workspace_root is required"`.
- Empty strings count as missing.

## workspace-reset-complete-example
### Real reset (hard reset)
```bash
curl -X POST http://localhost/tools/workspace.reset-complete \
  -H "Content-Type: application/json" \
  -d '{
        "reset_token": "a1b2c3d4e5f6...",
        "workspace_root": "/path/to/my/workspace"
      }'
```
Response (HTTP `200`):
```json
{
  "reset": true,
  "workspace_root": "/path/to/my/workspace"
}
```

### Dry-run preview
```bash
curl -X POST http://localhost/tools/workspace.reset-complete \
  -H "Content-Type: application/json" \
  -d '{
        "reset_token": "a1b2c3d4e5f6...",
        "workspace_root": "/path/to/my/workspace",
        "dry_run": true
      }'
```
Response (HTTP `200`):
```json
{
  "dry_run": true,
  "would_reset": "/path/to/my/workspace"
}
```

## workspace-reset-complete-errors
| Condition | HTTP Status | Message |
|---|---|---|
| `reset_token` missing | 400 Bad Request | `"reset_token is required"` |
| `workspace_root` missing | 400 Bad Request | `"workspace_root is required"` |
| Token not found in map | 400 Bad Request | `"invalid or expired reset_token"` |
| Token expired (after 5 min) | 400 Bad Request | `"reset_token has expired"` |
| `workspace_root` belongs to no registered workspace | 403 Forbidden | `"workspace_root does not belong to any registered workspace — reset denied"` |
| Token workspace ID differs from validated workspace | 403 Forbidden | `"workspace_root resolves to a different workspace than the one bound at backup phase — reset denied"` |
| Git reset command fails | 500 Internal Server Error | `"reset failed: <git command output>"` |
| Workspace repository unavailable | 403 Forbidden | `"workspace repository unavailable — cannot validate workspace_root ownership"` |
| Internal error during workspace lookup | 500 Internal Server Error | `"workspace ownership check failed: <error>"` |

## workspace-reset-complete-antipatterns
- **Do not call this tool without a prior backup.** The token does not exist, so the server returns `400` `"invalid or expired reset_token"`. Always call `workspace.reset-with-backup` first.
- **Do not send a different `workspace_root` than the backup phase.** The server rejects mismatched workspace IDs with `403`. Send the same path.
- **Do not reuse an expired token.** Tokens expire after 5 minutes and return `400` `"reset_token has expired"`. Request a new token.
- **Do not omit `dry_run` when you only want a preview.** Without `dry_run=true`, the handler runs a destructive `git reset --hard`.
- **Do not send an unregistered workspace path.** The server returns `403`. Register the workspace path in the workspace repository first.

<!-- Provenance: internal/infra/httpapi/workspace/workspace_reset.go, ukar-mcp/src/tools/workspace_reset.ts -->
