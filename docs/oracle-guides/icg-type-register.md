title: "icg.type-register - Register an entity type in the ICG schema."
namespace: oracle
domain: tools
tags: [icg, type, register, schema, entity]
related_tools: [icg.type-list, icg.relation-register, icg.relation-list]
search_phrases:
  - "How do I register a new entity type in ICG?"
  - "Register an entity type with icg.type-register"
  - "Add a custom type to the ICG schema through the API"
  - "icg.type-register payload format"

## icg-type-register
`icg.type-register` creates a new entity type in the ICG (Integrated Cloud Graph) schema. Send a JSON payload with the type identifier and a readable label. You can also send optional parent types for inheritance. You can also send an optional metadata schema for instances of this type.

## icg-type-register-parameters
| Parameter | Type | Required/Optional | Result if omitted |
|-----------|------|-------------------|-------------------|
| `id` | string | **Required** | Validation rejects the request. |
| `label` | string | **Required** | Validation rejects the request. |
| `parent_types` | array of strings | Optional | The tool creates no parent relationship. |
| `metadata_schema` | record (string to unknown) | Optional | The tool attaches no metadata validation schema. |

## icg-type-register-example
```bash
curl -X POST http://<host>/tools/icg.type-register \
  -H "Content-Type: application/json" \
  -d '{
        "id": "com.example.webapp",
        "label": "Web Application",
        "parent_types": ["com.example.software"],
        "metadata_schema": {
          "language": "string",
          "framework": "string",
          "version": "string"
        }
      }'
```
Expected response on success: HTTP 200 OK. The body is empty or contains a standard success payload.

## icg-type-register-errors
- **400 Bad Request** - The payload misses `id` or `label`, or fails type validation. For example, `parent_types` is not an array of strings.
- **409 Conflict** - A type with the same `id` already exists in the schema. This depends on registry conflict handling.

## icg-type-register-antipatterns
- **Omit required fields (`id` or `label`).** The service rejects the request with HTTP 400.
- **Send empty strings for `id` or `label`.** Empty strings pass syntax checks but carry no meaning. They cause lookup errors later.
- **Use unsupported types in `metadata_schema`.** For example, do not send nested objects when the schema expects simple key-value definitions. This causes validation errors.
