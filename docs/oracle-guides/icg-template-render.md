title: "icg.template-render - Render a template for all entities of a type in an environment"
namespace: oracle
domain: tools
tags: [icg, template, render, http, api]
related_tools: [icg.template-register, icg.template-list]
search_phrases:
  - "How do I render an ICG template for an entity type and environment?"
  - "POST request to render a template at /tools/icg.template-render"
  - "Get rendered template output with ICG"
  - "What JSON payload does icg.template-render require?"

## icg-template-render
The `icg.template-render` tool renders a registered template for all entities of one type in one environment.
It accepts HTTP `POST` requests at `/tools/icg.template-render`.
The handler reads the JSON payload and calls `ICGTemplateSvc.RenderTemplate`.
On success, it returns HTTP 200 with `{ "output": <string> }`.

## icg-template-render-parameters
| Parameter | Type | Required | Behavior when omitted |
|-----------|------|----------|-----------------------|
| `entity_type` | string | Yes | `httputil.DecodeJSON` fails and returns HTTP 400. |
| `env` | string | Yes | `httputil.DecodeJSON` fails and returns HTTP 400. |

Send both fields in the POST JSON body.
The response contains only the `output` string field.

## icg-template-render-example
```bash
curl -X POST http://localhost:8080/tools/icg.template-render \
  -H "Content-Type: application/json" \
  -d '{
        "entity_type": "User",
        "env": "production"
      }'
```

### Expected response (HTTP 200)
```json
{
  "output": "rendered template content ..."
}
```

Malformed JSON or missing required fields return an error. See the Errors section.

## icg-template-render-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| Invalid JSON or missing required fields | 400 Bad Request | Error message from `httputil.DecodeJSON` |
| `ICGTemplateSvc.RenderTemplate` returns an error | Determined by `icgErr(err)` | The error `Error()` string |
| Unexpected internal failure (panic) | 500 Internal Server Error | Default server error payload |

The provided code does not show the `icgErr` status code mapping.

## icg-template-render-antipatterns
- Do not use GET or other HTTP methods. The handler accepts only POST and returns 404 or 405 for other methods.
- Do not omit `entity_type` or `env`. Decoding fails with 400 and rendering does not start.
- Do not rely on extra fields. The decoder ignores them and they do not affect rendering.
- Do not expect keys other than `output` in the response. The handler returns only `{ "output": <string> }`.
