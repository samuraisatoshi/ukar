---
title: "mcp-streamable-http — Native Go Streamable HTTP MCP and API keys"
namespace: oracle
domain: workflows
tags: [mcp, streamable-http, api-key, tailscale, tool-policy, profiles, acp]
related_tools: [security.api-key-create, security.api-key-list, security.api-key-revoke, ref.read, healthcheck]
search_phrases:
  - "how do I connect a harness to ukar-core over Streamable HTTP MCP"
  - "create or revoke a scoped MCP API key for Tailscale"
  - "workspace resolution order on /mcp/{profile}"
  - "use register-all.js with --transport http"
---

## mcp-streamable-http
`ukar-core` serves MCP `2025-03-26` natively at `/mcp/{profile}` with zero Node processes in runtime.
Supported profiles are `core`, `code`, `infra`, `data`, `kanban`, `workspace`, `system`, `security`, and `all`.
`POST /mcp/{profile}` handles JSON-RPC calls, `GET /mcp/{profile}` opens an SSE stream, and `DELETE /mcp/{profile}` closes the session.
Use `/mcp/core` for the lean 25-tool surface.
Use `/mcp/v1/stream` only for ephemeral swarm and cloud bot workers.

## workspace-resolution
`tools/call` resolves the target workspace fail-closed in this order:
1. `workspace_id` or `workspaceId` inside the tool arguments.
2. `X-Ukar-Workspace` HTTP request header.
3. `workspace_id` URL query parameter.
4. Cached workspace bound to `Mcp-Session-Id`.

Never set `UKAR_WORKSPACE_ID` globally in harness configuration files.

## auth-and-api-keys
Direct loopback requests without an `Authorization` header stay open for local development.
Proxied requests (such as `tailscale serve`), non-loopback binds, and explicit `Authorization` headers validate against `UKAR_API_TOKEN` or PostgreSQL `mcp_api_keys`.
Manage persistent SHA-256-hashed keys with the CLI or the `security` profile:
- `ukar-core api-key create --name laptop --workspaces ukar --profiles core,code --ttl-days 30`
- `ukar-core api-key list`
- `ukar-core api-key revoke --id <key_id>`
- MCP tools: `security.api-key-create`, `security.api-key-list`, and `security.api-key-revoke`.

Add external host names to `UKAR_CONSOLE_ALLOWED_HOSTS` when you serve behind Tailscale.

## harness-registration
Run `node scripts/register-all.js --harness all --profile split --transport http --base-url http://127.0.0.1:6583`.
Pass `--api-key <token>` for remote or Tailscale endpoints.
Pass `--transport stdio` to keep the TypeScript `ukar-mcp` servers as fallback.
OpenCode plugins and Claude Code hooks remain in TypeScript and JavaScript.

## antipatterns
- Do not point harnesses to `/mcp/v1/stream`; that endpoint enforces ephemeral bot tokens.
- Do not edit `internal/infra/mcphttp/catalog/tool-catalog.json` by hand; run `make mcp-catalog`.
- Do not store raw API keys in repository files.
