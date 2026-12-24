title: "icg.template-register - Register a Go template for an entity type"
namespace: oracle
domain: tools
tags: [icg, template, register, go, http, api]
related_tools: []
search_phrases:
  - "How do I register a template for an entity type in ICG?"
  - "icg.template-register endpoint example"
  - "Register a Go template with POST /tools/icg.template-register"
  - "API call to add a new template in ICG"

## icg-template-register
The `icg.template-register` tool accepts HTTP `POST` requests at `/tools/icg.template-register`.
It registers a Go template for one entity type.
The JSON payload requires `entity_type` and `template_body`.
It also accepts an optional `description`.
The handler calls `ICGTemplateSvc.RegisterTemplate`.
On success, it returns HTTP 201 Created with the new `icg.Template` JSON object.
On failure, `icgErr(err)` maps decoding or service errors to HTTP error responses.

## icg-template-register-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `entity_type` | string | Yes | Identifier of the entity type for the template. |
| `template_body` | string | Yes | Raw Go template source code. |
| `description` | string | No | Optional free-form description of the template. |

Send all parameters in the JSON request body.
If you omit a required field, `httputil.DecodeJSON` rejects the request with an HTTP error.

## icg-template-register-example
```bash
curl -X POST http://localhost:8080/tools/icg.template-register \
  -H "Content-Type: application/json" \
  -d '{
        "entity_type": "order",
        "template_body": "{{ .ID }} - {{ .Amount }}",
        "description": "Template for rendering order summaries"
      }'
```

### Successful response (HTTP 201)
```json
{
  "id": "tmpl-12345",
  "entity_type": "order",
  "template_body": "{{ .ID }} - {{ .Amount }}",
  "description": "Template for rendering order summaries",
  "created_at": "2024-08-22T14:35:00Z"
}
```
The domain model defines the exact fields of the returned `icg.Template`.

## icg-template-register-errors
| Condition | HTTP Status | Response body |
|-----------|-------------|---------------|
| Invalid JSON or missing required fields | Varies (from `httputil.DecodeJSON`) | Error message from `DecodeJSON` |
| `ICGTemplateSvc.RegisterTemplate` returns an error | Determined by `icgErr(err)` (for example, 400, 409, 500) | The error `Error()` string |

The `icgErr(err)` implementation defines the exact HTTP status code for service errors.

## icg-template-register-antipatterns
- Do not omit `entity_type` or `template_body`. The request fails during JSON decoding before reaching the service.
- Do not send `"description": null`. Omit `description` instead because `null` can fail non-null string validation.
- Do not expect HTTP 200 on success. The endpoint returns HTTP 201 Created.
- Do not use GET or other HTTP methods. The route accepts only POST and returns 404 Not Found for other methods.

---
Source: `handler_template.go`, `icg.ts`.
