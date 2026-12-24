title: "agent.inbox-drain - Drain own durable A2A inbox (destructive)"
namespace: oracle
domain: tools
tags: [inbox, drain, agent, http, A2A, messages]
related_tools: [agent.inbox-status]
search_phrases:
  - "How to drain an agent inbox via API"
  - "Get pending messages from the agent session inbox"
  - "Endpoint to empty an agent inbox"
  - "Retrieve messages and mark them as ack using agent.inbox-drain"

## agent-inbox-drain

`POST /tools/agent.inbox-drain` consumes pending messages from a durable A2A inbox for an agent.

The request accepts three addressing modes:

- `instance_id`: addresses the inbox directly.
- `agent_id`: the agent `session_id`. The handler derives `instance_id` deterministically with SHA-1. If `inboxIdentityResolver` exists, the same `agent_id` also drains the durable identity inbox (`workspace` + `alias`) of the fixed session.
- `workspace_id` + `alias`: addresses the durable identity inbox explicitly.

The handler removes duplicate addresses and keeps a stable order. For multiple targets, it merges messages by sequence order (`Seq`) before returning them.

The response contains:

- `instance_id`: ID of the first target.
- `messages`: list of `InboxMessage` objects from `ukar-core/internal/domain/agentregistry`.
- `count`: total number of returned messages.

The drain **marks messages as acked**. The server does not deliver them again.

## agent-inbox-drain-parameters

| Name | Type | Required | Notes |
|------|------|----------|-------|
| `instance_id` | string | optional | Direct inbox identifier. Provide at least one valid address group. |
| `agent_id` | string | optional | Agent `session_id`. Derives `instance_id` and also drains the durable identity inbox when a resolver exists. |
| `workspace_id` | string | optional | Part of the durable identity address. Requires `alias`. |
| `alias` | string | optional | Completes `workspace_id` for the durable identity address. |

> **Presence rule:** Supply at least one group: `instance_id`, or `agent_id`, or (`workspace_id` and `alias`). Otherwise, the server returns **400 Bad Request**.

## agent-inbox-drain-example

```bash
curl -X POST http://localhost:8080/tools/agent.inbox-drain \
     -H "Content-Type: application/json" \
     -d '{
           "agent_id": "my-session-123"
         }'
```

**Expected response (example)**

```json
{
  "instance_id": "e3b0c442-98fc-1c14-9afc-6d80a7c2c9f5",
  "messages": [
    {
      "id": "msg-01",
      "seq": 1,
      "payload": { "type": "text", "content": "hello" },
      "metadata": { "timestamp": "2026-08-22T12:34:56Z" }
    },
    {
      "id": "msg-02",
      "seq": 2,
      "payload": { "type": "command", "command": "run" },
      "metadata": { "timestamp": "2026-08-22T12:35:01Z" }
    }
  ],
  "count": 2
}
```

*`ukar-core/internal/domain/agentregistry` defines `InboxMessage` fields. Those fields can change.*

## agent-inbox-drain-errors

| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| Missing all identifiers (`instance_id`, `agent_id`, or `workspace_id`+`alias`) | 400 Bad Request | `"instance_id, agent_id, or workspace_id+alias is required"` |
| `inbox.DrainPending` returns an error | 500 Internal Server Error | Error message from `DrainPending` (for example, `"database connection failed"`). |
| JSON decode failure (invalid payload) | Handled by `httputil.DecodeJSON` | Error response from `httputil` (usually 400). |

## agent-inbox-drain-antipatterns

- **Do not omit all identifiers.** The endpoint returns 400. Always supply at least one valid group.
- **Do not rely on authorization checks for `workspace_id`/`alias`.** The code does not verify permissions for this path. Reading another agent inbox can expose private messages.
- **Do not send matching `instance_id` and `agent_id` together.** The handler discards duplicates, which wastes work.
- **Do not assume the call is non-destructive.** Drain marks all returned messages as acked. Repeated calls can return an empty list.
- **Do not expect cross-inbox ordering without internal `Seq`.** The merge relies on `Seq`. Without global sequence numbers, order can vary.
