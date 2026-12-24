title: "icg.test-graph - Run structural graph tests for an environment"
namespace: oracle
domain: tools
tags: [icg, graph, test, environment]
related_tools: []
search_phrases:
  - "How do I run ICG graph tests for an environment?"
  - "Run icg.test-graph with the env parameter"
  - "Run a structural graph test through the HTTP API"
  - "POST /tools/icg.test-graph JSON payload"

## icg-test-graph
The `icg.test-graph` tool accepts HTTP `POST` requests at `/tools/icg.test-graph`.
The JSON payload requires a string `env` field for the target environment.
The handler decodes the request, checks that `env` is present, and calls `ICGGraphTestSvc.TestGraph`.
On success, it returns `GraphTestResult` with HTTP 200.

## icg-test-graph-parameters
| Parameter | Type | Required | Behavior when missing or invalid |
|-----------|------|----------|----------------------------------|
| `env` | string | Yes | If empty, returns 400 Bad Request with `"env is required"`. If JSON decoding fails, `httputil.DecodeJSON` returns 400. |

## icg-test-graph-example
```bash
curl -X POST http://localhost:8080/tools/icg.test-graph \
  -H "Content-Type: application/json" \
  -d '{"env":"staging"}'
```

### Possible successful response (HTTP 200)
```json
{
  // fields of icgapp.GraphTestResult (implementation defines the exact shape)
}
```

### Error responses

Missing `env`:
```json
{
  "error": "env is required"
}
```

Invalid JSON returns HTTP 400 from `httputil.DecodeJSON`.

Internal service error from `ICGGraphTestSvc.TestGraph`:
```json
{
  "error": "<service error message>"
}
```

## icg-test-graph-errors
| Condition | HTTP Status | Exact message |
|-----------|-------------|---------------|
| `env` field empty | 400 | `env is required` |
| Invalid JSON body | 400 | Message from `httputil.DecodeJSON` |
| `ICGGraphTestSvc.TestGraph` returns an error | 500 | `<error.Error()>` from the service |

## icg-test-graph-antipatterns
- Do not omit `env`. The tool cannot infer the target environment and returns 400.
- Do not use a non-POST method such as GET or PUT. The route accepts only `POST` and returns 404 or 405 for other methods.
- Do not send a non-string `env`. The contract expects a string, so the service can reject other types.
- Do not assume a fixed response schema. The Go application defines `GraphTestResult`, so treat the response as opaque JSON.
