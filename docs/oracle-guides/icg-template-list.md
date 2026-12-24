title: "icg.template-list — List all registered codegen templates."
namespace: oracle
domain: tools
tags: [icg, template, list, codegen]
related_tools: [icg.template-register, icg.template-render]
search_phrases:
  - "How can I list all registered ICG templates?"
  - "Get the list of code generation templates via the ICG tool"
  - "Show me every template stored in the ICG system"
  - "Retrieve ICG template list with an API call"

## icg-template-list
The **icg.template-list** tool is exposed as a POST endpoint (`/tools/icg.template-list`). When invoked, it calls the underlying `ICGTemplateSvc.ListTemplates` service method, which returns a slice of `icg.Template` objects. The handler then returns a JSON payload containing the array of templates under the key `templates` and the total number of templates under `count`. If the service returns `nil`, the handler normalizes the result to an empty slice.

## icg-template-list-parameters
This endpoint does **not require any request parameters or body fields**. The handler does not decode any JSON payload; it simply forwards the request context to the service layer.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| *(none)* | – | – | The call carries no input data. |

## icg-template-list-example
```bash
# Example: list all templates (no body needed)
curl -X POST http://localhost:8080/tools/icg.template-list \
     -H "Content-Type: application/json"

# Expected successful response (HTTP 200)
{
  "templates": [
    {
      "id": "tmpl-123",
      "entity_type": "service",
      "body": "...",
      "description": "Service scaffolding template"
    },
    {
      "id": "tmpl-456",
      "entity_type": "component",
      "body": "...",
      "description": "UI component template"
    }
  ],
  "count": 2
}
```

If no templates are registered, the response will be:

```json
{
  "templates": [],
  "count": 0
}
```

## icg-template-list-errors
| Condition | HTTP status (as emitted by `httputil.WriteError`) | Message |
|-----------|----------------------------------------------------|---------|
| `ICGTemplateSvc.ListTemplates` returns an error | Determined by `icgErr(err)` (typically 4xx/5xx) | The error string returned by the service (`err.Error()`). |

The exact status code depends on the error mapping implemented in `icgErr`, which is not shown in the provided code.

## icg-template-list-antipatterns
- **Using GET instead of POST** – The handler is registered only for POST; a GET request will result in a 404 or method‑not‑allowed response.
- **Sending a JSON body** – The handler does not decode any payload; providing a body is unnecessary and may cause confusion.
- **Expecting other field names** – The response format is fixed (`templates` and `count`). Trying to read different keys will fail.
- **Assuming a non‑JSON response** – The endpoint always returns JSON; other content types are not supported.

<!-- source: /Users/alice/Documents/DevLabs/typescript/ukar/internal/infra/httpapi/icg/handler_template.go, /Users/alice/Documents/DevLabs/typescript/ukar/ukar-mcp/src/tools/icg.ts -->