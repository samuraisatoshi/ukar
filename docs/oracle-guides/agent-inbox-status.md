title: "agent.inbox-status - Non-destructive count of your own pending A2A inbox messages"
namespace: oracle
domain: tools
tags: [inbox, status, pending, agent, a2a, count]
related_tools: [agent.inbox-drain]
search_phrases:
  - "How can I check how many inbox messages are still pending for my agent?"
  - "Get the number of unacknowledged messages in my A2A inbox without draining it"
  - "What is the pending count for a given agent_id or instance_id in Ukar?"
  - "Is there a way to verify a sent message was consumed by checking inbox status?"

## agent-inbox-status

`agent.inbox-status` returns the count of unacknowledged (pending) messages in a durable A2A inbox.

This endpoint is **non-destructive**. It reads only the pending count and never removes messages.

It accepts the same address fields as `agent.inbox-drain`: `workspace_id` + `alias`, `agent_id`, or `instance_id`.

If the inbox implements `pendingCounter`, the handler sums pending counts across all resolved addresses and returns the total. If it does not, the handler returns **501 Not Implemented**.

The request and response use JSON. The response contains one integer field: `pending`.

---

## agent-inbox-status-parameters

| Name | Type | Required | Notes |
|------|------|----------|-------|
| `workspace_id` | string | optional (pair with `alias`) | Addresses a durable identity inbox (CD-1278). No auth check runs. Use only for your own identity. |
| `alias` | string | optional (requires `workspace_id`) | Completes `workspace_id` to form the identity address. |
| `agent_id` | string | optional | Stable profile name or session ID. May also resolve an identity inbox via `inboxIdentityResolver`. |
| `instance_id` | string | optional | Explicit inbox instance identifier. |

> **Requirement:** Supply at least one group: `workspace_id` + `alias`, `agent_id`, or `instance_id`. Otherwise, the handler returns **400 Bad Request**.

---

## agent-inbox-status-example

```bash
curl -X POST http://localhost:8080/tools/agent.inbox-status \
     -H "Content-Type: application/json" \
     -d '{"agent_id":"my-session-42"}'
```

**Possible successful response (HTTP 200):**

```json
{
  "pending": 3
}
```

*Alternative address using `instance_id`:*

```bash
curl -X POST http://localhost:8080/tools/agent.inbox-status \
     -H "Content-Type: application/json" \
     -d '{"instance_id":"f1a2b3c4-d5e6-7f89-0abc-def123456789"}'
```

*Alternative address using `workspace_id`/`alias`:*

```bash
curl -X POST http://localhost:8080/tools/agent.inbox-status \
     -H "Content-Type: application/json" \
     -d '{"workspace_id":"ws-123","alias":"default"}'
```

---

## agent-inbox-status-errors

| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| Missing all address fields (`workspace_id`+`alias`, `agent_id`, `instance_id`) | 400 Bad Request | `"workspace_id+alias, agent_id, or instance_id is required"` |
| Inbox does not implement `pendingCounter` | 501 Not Implemented | `"inbox does not support pending counts"` |
| `CountPending` returns an error (for example, DB failure) | 500 Internal Server Error | Error message from `CountPending` (`err.Error()`). |
| Invalid JSON body | Handled by `httputil.DecodeJSON` | Usually 400 Bad Request with a decode error from `httputil`. |

---

## agent-inbox-status-antipatterns

- **Do not send `workspace_id` without `alias`.** The handler ignores the incomplete pair and returns 400.
- **Do not use another agent `workspace_id`/`alias`.** No authorization check runs for this mode. Reading another identity can expose internal counts.
- **Do not rely on `pending` for strict synchronization.** The count is a snapshot. A drain can run right after your call, so zero does not mean the inbox stays empty.
- **Do not call this on an inbox without `pendingCounter`.** The endpoint returns 501. Verify that the inbox supports pending counts (for example, `PgAgentInboxRepo`).

/* Provenance: Go file internal/infra/httpapi/agents/inbox.go; TypeScript file ukar-mcp/src/tools/agentsession.ts */
