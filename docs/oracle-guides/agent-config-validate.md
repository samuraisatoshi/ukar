title: "agent.config.validate - Validate the agents.yaml configuration file"
namespace: oracle
domain: tools
tags: [validation, yaml, agents, tool_filter, port, name, domain]
related_tools: [agent.config.validate]
search_phrases:
  - "How can I check if my agents.yaml file is valid?"
  - "Validate the agents configuration via the Ukar API"
  - "What errors does agent.config.validate return for bad agent entries?"
  - "Is there an endpoint to verify agent ports and tool filters?"

## agent-config-validate

`agent.config.validate` exposes the `GET /tools/agent.config.validate` HTTP endpoint.

The handler reads the file path passed to `NewAgentConfigHandlers` (usually from an environment variable). It validates the file against a strict schema:

- `version`: the parser reads it, but code does not enforce rules on it.
- `agents`: array of objects. Each object requires:
  - `name`: non-empty string matching `^[a-z][a-z0-9-]{1,63}$`.
  - `domain`: non-empty string.
  - `port`: unique integer from `8001` to `8999` inclusive.
  - `tool_filter`: optional list of strings. Each entry must appear in the hard-coded allowlist (for example, `deploy-*` or `healthcheck`).

If any rule fails, the handler returns HTTP **422 Unprocessable Entity** with `valid:false` and an `errors` list. If the handler cannot read or parse the file, it returns the same error structure.

If the YAML is valid but defines no agents, the handler returns `valid:true` and a warning (`no agents defined`).

Response JSON shape:

```json
{
  "valid": true|false,
  "errors": [{ "path": "...", "value": "...", "message": "..." }],
  "warnings": [{ "path": "...", "message": "..." }]
}
```

The endpoint does not require or read a request body or query parameters.

## agent-config-validate-parameters

| Parameter | Type | Required | Default / Behavior if missing |
|-----------|------|----------|--------------------------------|
| *none* | - | - | The tool accepts no input. The handler validates the server-side file path configured at handler creation. |

## agent-config-validate-example

### Successful validation (no issues)

```bash
curl -s -X GET http://localhost:8080/tools/agent.config.validate
```

```json
{
  "valid": true,
  "errors": [],
  "warnings": []
}
```

### Validation with errors (multiple problems)

```bash
curl -s -X GET http://localhost:8080/tools/agent.config.validate
```

```json
{
  "valid": false,
  "errors": [
    {
      "path": "agents[0].name",
      "value": "Invalid_Name",
      "message": "name must match ^[a-z][a-z0-9-]{1,63}$"
    },
    {
      "path": "agents[1].port",
      "value": "9000",
      "message": "port out of range [8001,8999]"
    },
    {
      "path": "agents[2].tool_filter[0]",
      "value": "unknown-tool",
      "message": "tool_filter entry not in allowlist"
    }
  ],
  "warnings": []
}
```

### Warning when no agents exist

```bash
curl -s -X GET http://localhost:8080/tools/agent.config.validate
```

```json
{
  "valid": true,
  "errors": [],
  "warnings": [
    {
      "path": "agents",
      "message": "no agents defined"
    }
  ]
}
```

## agent-config-validate-errors

| Condition | HTTP status | JSON `path` | JSON `message` |
|-----------|-------------|-------------|----------------|
| File read fails (`os.ReadFile` error) | 422 | `$` | `file not found` |
| YAML parse fails (`yaml.Unmarshal` error) | 422 | `$` | `invalid YAML: <error from yaml lib>` |
| Missing `name` | 422 | `agents[i].name` | `name is required` |
| `name` fails regex | 422 | `agents[i].name` | `name must match ^[a-z][a-z0-9-]{1,63}$` |
| Missing `domain` | 422 | `agents[i].domain` | `domain is required` |
| Missing `port` (`0`) | 422 | `agents[i].port` | `port is required` |
| `port` outside 8001-8999 | 422 | `agents[i].port` | `port out of range [8001,8999]` |
| Duplicate `port` across agents | 422 | `agents[i].port` | `duplicate port: also used by "<first-owner-name>"` |
| `tool_filter` entry outside allowlist | 422 | `agents[i].tool_filter[j]` | `tool_filter entry not in allowlist` |

## agent-config-validate-antipatterns

- **Do not send a request body or query parameters.** The handler ignores all request payloads.
- **Do not try to validate a client-supplied file path.** The handler fixes the path at creation from an environment variable. It ignores request paths.
- **Do not expect HTTP 200 for every response.** Validation failures return **422 Unprocessable Entity**. Treat 422 as validation feedback, not a transport error.
- **Do not rely on error or warning order.** The code appends errors in discovery order. That order can change.
- **Do not try to edit the allowlist at runtime.** `toolFilterAllowlist` is a compile-time constant map. Configuration changes cannot add entries.
- **Do not use ports outside 8001-8999.** The validator reports out-of-range ports as errors and does not correct them.
- **Do not treat an empty `agents` array warning as a failure.** The response includes `no agents defined` and still sets `valid:true`.
- **Do not assume the validator checks `version`.** The parser reads `version` without enforcing rules on it.
- **Do not assume duplicate agent names cause an error.** The validator checks duplicate ports only, not duplicate names.
- **Do not expect stack traces on failure.** For security, errors omit stack traces and absolute paths. They return only the message and offending value.
