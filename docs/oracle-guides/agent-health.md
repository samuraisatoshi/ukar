title: "agent.health - Report agent instance health (heartbeat)"
namespace: oracle
domain: tools
tags: [agent, health, heartbeat, auth, rate-limit]
related_tools: [agent.health, agent.route, agent.launch-domain]
search_phrases:
  - "How do I send a heartbeat for an agent instance?"
  - "What endpoint reports agent load and registration token?"
  - "How to authenticate a request to agent.health?"

## agent-health

`agent.health` exposes the HTTP endpoint `POST /tools/agent.health`. It records a heartbeat from an agent instance.

Include these fields in each request:

- Header `X-Agent-Instance-ID`: unique identifier of the calling instance.
- JSON body `load`: integer CPU or workload percentage from 0 to 100.
- JSON body `registration_token`: matches the raw `UKAR_AGENT_TOKEN` value or the derived token `HMAC-SHA256(secret, instanceID)`.

The handler validates the token in constant time and limits calls to **1 request per 10 seconds per instance**. It stores the heartbeat via `AgentSchedulerService.RecordHeartbeat` and returns **204 No Content** on success.

If `UKAR_AGENT_TOKEN` is empty at server start, authentication stays disabled. Every request then returns **503 Service Unavailable** (`"agent auth not configured"`).

## agent-health-parameters

| Name | Type | Required | Notes |
|------|------|----------|-------|
| Header `X-Agent-Instance-ID` | string | yes | Non-empty ID. Used for rate limiting and per-instance token derivation. |
| `load` | integer | yes | Must be from 0 to 100 inclusive. |
| `registration_token` | string | yes | Matches raw `UKAR_AGENT_TOKEN` or derived `HMAC-SHA256(secret, instanceID)`. |

If a required field is missing or invalid, the handler returns an error from the table below.

## agent-health-example

### Successful heartbeat

```bash
curl -X POST http://localhost:8080/tools/agent.health \
  -H "Content-Type: application/json" \
  -H "X-Agent-Instance-ID: abc123" \
  -d '{
        "load": 42,
        "registration_token": "my-secret-token"
      }' -v
```

**Response**

```
HTTP/1.1 204 No Content
```

### Error examples

*Missing `X-Agent-Instance-ID` header*

```bash
curl -X POST http://localhost:8080/tools/agent.health \
  -H "Content-Type: application/json" \
  -d '{"load":10,"registration_token":"tok"}' -v
```

```
HTTP/1.1 401 Unauthorized
X-Agent-Instance-ID header is required
```

*Load out of range*

```bash
curl -X POST http://localhost:8080/tools/agent.health \
  -H "Content-Type: application/json" \
  -H "X-Agent-Instance-ID: abc123" \
  -d '{"load":150,"registration_token":"tok"}' -v
```

```
HTTP/1.1 400 Bad Request
load must be between 0 and 100
```

*Invalid registration token*

```bash
curl -X POST http://localhost:8080/tools/agent.health \
  -H "Content-Type: application/json" \
  -H "X-Agent-Instance-ID: abc123" \
  -d '{"load":20,"registration_token":"bad"}' -v
```

```
HTTP/1.1 401 Unauthorized
invalid registration token
```

*Rate limit exceeded (more than 1 request per 10 s)*

```bash
# Second request within 10 seconds
curl -X POST http://localhost:8080/tools/agent.health \
  -H "Content-Type: application/json" \
  -H "X-Agent-Instance-ID: abc123" \
  -d '{"load":20,"registration_token":"my-secret-token"}' -v
```

```
HTTP/1.1 429 Too Many Requests
heartbeat rate limit exceeded (1 req/10s)
```

## agent-health-errors

| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| Missing `X-Agent-Instance-ID` header | 401 Unauthorized | `"X-Agent-Instance-ID header is required"` |
| Invalid JSON body or size over 4 KB | 400 Bad Request | Error from `httputil.DecodeJSON` |
| `load` outside 0-100 | 400 Bad Request | `"load must be between 0 and 100"` |
| Empty `UKAR_AGENT_TOKEN` at boot | 503 Service Unavailable | `"agent auth not configured"` |
| Token does not match raw or derived token | 401 Unauthorized | `"invalid registration token"` |
| Rate limit exceeded (<= 10 s per instance) | 429 Too Many Requests | `"heartbeat rate limit exceeded (1 req/10s)"` |
| Instance ID absent from scheduler | 404 Not Found | `"instance not found"` |
| Unexpected internal error while recording | Not defined in code | - |

## agent-health-antipatterns

- **Do not omit `X-Agent-Instance-ID`.** The handler returns 401. This header is mandatory for auth and rate limiting.
- **Do not send `load` outside 0-100.** The handler returns 400. Send a valid percentage.
- **Do not send a stale or wrong `registration_token`.** The handler accepts only the current `UKAR_AGENT_TOKEN` or derived per-instance token. Other tokens return 401.
- **Do not send more than one heartbeat in 10 seconds.** The token bucket limiter returns 429. Space calls at least 10 seconds apart.
- **Do not start the service without `UKAR_AGENT_TOKEN`.** Authentication stays disabled and all calls return 503. Set the variable before startup.
- **Do not expect a JSON body on success.** The endpoint returns **204 No Content**. Treat 204 as success without parsing a body.

<!-- Provenance: Go - internal/infra/httpapi/agents/ops_extended.go; TypeScript - ukar-mcp/src/tools/agentsession.ts -->
