# Remote Tailscale MCP for External Agents

`ukar-core` serves Streamable HTTP MCP profiles at `/mcp/{profile}`.
External agents such as GrokBot, GeminiTasks, and remote harnesses can connect over Tailscale HTTPS.
Each agent uses its own scoped API key.

## Security model

- Loopback requests stay open for local tools when no `Authorization` header is sent.
- Tailscale Serve adds forwarding headers, so `ukar-core` never grants loopback bypass to remote callers.
- Each remote agent authenticates with a SHA-256-hashed PostgreSQL API key restricted to specific workspaces and profiles.
- Every MCP session (`POST`, `GET` SSE, and `DELETE`) is bound to the API key that created it.
- Cross-key session reuse returns HTTP `404` and leaves the target session intact.
- Scoped API keys share no rate-limit bucket; exhausted keys receive HTTP `429` with `Retry-After`.
- Structured `mcp_audit` logs record `key_id`, `profile`, `tool`, `workspace_id`, `status`, and `duration_ms`.
- Audit logs and `remote-probe` output never print raw API keys.

## Setup steps

1. Configure allowed Tailscale hostnames and rate limits on the `ukar-core` host:
   - `UKAR_CONSOLE_ALLOWED_HOSTS=<machine>.<tailnet>.ts.net`
   - `UKAR_API_TOKEN=<admin-token>` (required if you disable loopback bypass)
   - `UKAR_MCP_RATE_LIMIT_RPM=120` (set `0` to disable)
   - `UKAR_MCP_RATE_LIMIT_BURST=30`
   - Restart `ukar-core` after changing environment variables (for example `ukar-core service restart`).
2. Enable Tailscale HTTPS Serve:
   - Run `bash scripts/tailscale-serve.sh --enable`
   - Add `--dry-run` to preview commands without changing host state.
3. Issue one least-privilege API key per external agent:
   - `ukar-core api-key create --name <agent-name> --workspaces <workspace-id> --profiles code,kanban,workspace,data`
   - `ukar-core api-key create --name <other-agent> --workspaces <workspace-id> --profiles kanban,workspace,data`
   - Store each returned key in the agent's secret manager. The plaintext is shown once.
4. Point the external agent to the profile endpoints:
   - URL: `https://<machine>.<tailnet>.ts.net/mcp/<profile>`
   - Header: `Authorization: Bearer <agent-api-key>`
   - Header (optional): `X-Ukar-Workspace: <workspace-id>`
   - For standard harnesses, run `node scripts/register-all.js --harness all --transport http --base-url https://<machine>.<tailnet>.ts.net --api-key <key>`.
   - Clients that reject `.` in tool names (Antigravity, Gemini, Vertex AI, OpenAI strict regex) can append `?tool_style=underscore` to the MCP URL or send `X-Ukar-Tool-Style: underscore`. `ukar-core` lists underscore names and dispatches calls to the canonical dotted tools automatically. `register-all.js` adds `?tool_style=underscore` automatically for Antigravity HTTP entries.
5. Verify remote readiness:
   - Run `ukar-core remote-probe --url https://<machine>.<tailnet>.ts.net --key <agent-api-key> --profile core --workspace <workspace-id>`
   - Confirm JSON output shows `"ok": true`, `"session_closed": true`, and only a redacted `key_prefix`.

## Revocation

- List keys: `ukar-core api-key list`
- Revoke a compromised key: `ukar-core api-key revoke --id <key-id>`
- Disable Tailscale Serve: `bash scripts/tailscale-serve.sh --disable`

## Guardrail reminder

Remote agents follow the same governance rules as local harnesses.
They must call `kanban_next-step` before editing files and never pin `UKAR_WORKSPACE_ID` globally across workspaces.
