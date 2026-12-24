title: "icg.entity-get - Get an entity by ID"
namespace: oracle
domain: tools
tags: [icg, entity, get, id]
related_tools: []
search_phrases:
  - "How do I get an entity from ICG by its ID?"
  - "ICG tool to read entity details using ID"
  - "Get entity data from icg.entity-get endpoint"
  - "Read an ICG entity with a given ID via HTTP"

## icg-entity-get
The `icg.entity-get` tool reads a single entity from the ICG graph by its unique ID.
Call this tool with `POST /tools/icg.entity-get`.
Send a JSON body with the string field `id`.
When the request is valid, the service returns the entity JSON object.

## icg-entity-get-parameters
- **id**
  - **type:** string
  - **required:** yes
  - **description:** Unique identifier of the entity. If you omit `id` or send a non-string, validation rejects the request.

## icg-entity-get-example
```bash
curl -X POST http://<host>/tools/icg.entity-get \
  -H "Content-Type: application/json" \
  -d '{"id":"entity-12345"}'
```

Expected result: HTTP `200 OK` with a JSON object that contains the entity fields.
The exact shape depends on the entity definition in the ICG graph.

## icg-entity-get-errors
| Condition | HTTP status | Message (example) |
|-----------|-------------|-------------------|
| `id` field missing or not a string | 400 | `{"error":"invalid request payload"}` |
| Entity with the given `id` does not exist | 404 | `{"error":"entity not found"}` |
| Internal service failure | 500 | `{"error":"internal server error"}` |

Note: Only the `400` validation error comes directly from the TypeScript schema. The `404` and `500` cases are standard lookup errors.

## icg-entity-get-antipatterns
- **Do not use HTTP GET.** This endpoint accepts only `POST`. A `GET` request returns `404 Not Found`.
- **Do not send a non-string `id`.** The schema expects a string. Any other type triggers a `400` validation error.
- **Do not omit `id`.** The schema requires this field. Missing it triggers a `400` validation error.
- **Do not assume a fixed response shape.** The handler implementation is internal. Treat the response as an opaque JSON object.
