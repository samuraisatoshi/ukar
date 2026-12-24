title: "agent.status - Get handoff status for a work item"
namespace: oracle
domain: tools
tags: [agent, status, handoff, work_item]
related_tools: [agent.status]
search_phrases:
  - "How do I get the handoff status of a specific work item?"
  - "Agent status tool usage example"
  - "Retrieve system-level handoff summary with agent.status"

## agent-status

`agent.status` exposes the HTTP endpoint `GET /tools/agent.status`. It returns the handoff status for a work item.

When you pass the optional query parameter `work_item_id`, the endpoint returns the handoff state for that item. When you omit `work_item_id`, the service returns a system-level summary of all handoffs.

The Go HTTP mux and the TypeScript tool registry register this tool with the description: `"Get handoff status for a work item. Omit work_item_id for a system-level summary."`

## agent-status-parameters

| Name | Type | Required | Notes |
|------|------|----------|-------|
| `work_item_id` | string | optional | Valid work-item ID passed as `?work_item_id=...`. Omit it to get a system-level summary. |

## agent-status-example

### Request without `work_item_id` (system-level summary)

```http
GET /tools/agent.status HTTP/1.1
Host: example.com
```

### Request with `work_item_id`

```http
GET /tools/agent.status?work_item_id=abc123 HTTP/1.1
Host: example.com
```

*The source code does not define the exact JSON response shape. Inspect the returned payload for status details.*

## agent-status-errors

The source code defines no custom error responses for this endpoint. Only standard HTTP errors apply:

- 400 for malformed query parameters.
- 404 when the server does not find `work_item_id`.
- 500 for internal server errors.

## agent-status-antipatterns

- **Do not omit `work_item_id` when you need one item status.** The endpoint returns a system-wide summary instead of item details.
- **Do not pass an empty string for `work_item_id`.** The TypeScript wrapper sends the parameter only when non-empty. An empty value returns a system-level summary instead of an error.

<!-- Provenance: Go internal/infra/httpapi/agents/session.go; TypeScript ukar-mcp/src/tools/agentsession.ts -->
